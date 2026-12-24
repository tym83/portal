package keys_test

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/keys"
	"github.com/tym83/portal/internal/projection"
)

func file(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s + "\n")} }

func open(t *testing.T, f face.Face, dir fstest.MapFS) *keys.Ring {
	t.Helper()
	r, err := keys.Open(f, dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func check(t *testing.T, r *keys.Ring, key string, want projection.App) {
	t.Helper()
	got, ok, err := r.Match(key)
	if err != nil || got != want || ok != (want != "") {
		t.Fatalf("Match = %q, %v, %v; want %q", got, ok, err, want)
	}
}

func TestMatch(t *testing.T) {
	crm, finance := keys.New(face.Client, projection.CRM), keys.New(face.Client, projection.Finance)
	r := open(t, face.Client, fstest.MapFS{"crm.current": file(crm), "finance.current": file(finance), "finance.next": file("")})
	check(t, r, crm, projection.CRM)
	check(t, r, finance, projection.Finance)
	for _, k := range []string{"", " ", crm + "x", crm[:len(crm)-1], strings.ToUpper(crm), keys.New(face.Client, projection.CRM), keys.New(face.Partner, projection.CRM)} {
		check(t, r, k, "")
	}
}

// TestRotation: during the replacement both keys work; afterwards the old
// one stops without a restart.
func TestRotation(t *testing.T) {
	old, fresh := keys.New(face.Client, projection.CRM), keys.New(face.Client, projection.CRM)
	dir := fstest.MapFS{"crm.current": file(old)}
	r := open(t, face.Client, dir)
	check(t, r, old, projection.CRM)
	check(t, r, fresh, "")

	dir["crm.next"] = file(fresh)
	check(t, r, old, projection.CRM)
	check(t, r, fresh, projection.CRM)

	dir["crm.current"] = file(fresh)
	delete(dir, "crm.next")
	check(t, r, old, "")
	check(t, r, fresh, projection.CRM)
}

func TestOpenRefusals(t *testing.T) {
	good := keys.New(face.Client, projection.CRM)
	for _, c := range []struct {
		name string
		face face.Face
		dir  fstest.MapFS
		want string
	}{
		{"no keys", face.Client, fstest.MapFS{}, "crm.current"},
		{"another face's key", face.Partner, fstest.MapFS{"crm.current": file(good)}, "another face"},
		{"another application's key", face.Client, fstest.MapFS{"finance.next": file(good)}, "another face or application"},
		{"a short key", face.Client, fstest.MapFS{"crm.current": file("client.crm.c2hvcnQ")}, "malformed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := keys.Open(c.face, c.dir)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error with %q", err, c.want)
			}
			if strings.Contains(err.Error(), good) || strings.Contains(err.Error(), "c2hvcnQ") {
				t.Fatal("the error quotes the key")
			}
		})
	}
}

// TestBrokenFile: a key file that broke after the start is reported and
// matches nothing, while the other application keeps its access.
func TestBrokenFile(t *testing.T) {
	good := keys.New(face.Client, projection.CRM)
	dir := fstest.MapFS{"crm.current": file(good)}
	r := open(t, face.Client, dir)
	dir["finance.current"] = file("garbage")
	if app, ok, err := r.Match(good); !ok || app != projection.CRM || err == nil {
		t.Fatalf("Match = %q, %v, %v", app, ok, err)
	}
	for _, k := range []string{"garbage", ""} {
		if _, ok, err := r.Match(k); ok || err == nil {
			t.Fatalf("Match(%q) = %v, %v", k, ok, err)
		}
	}
}
