package store

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/projection"
)

var t0 = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

func opened(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(t.Context(), dir, face.Client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	s.now = func() time.Time { return t0 }
	s.reconciled(t, t0)
	return s
}

// reconciled lets guests in for a quarter of an hour from at.
func (s *Store) reconciled(t *testing.T, at time.Time) {
	t.Helper()
	s.exec(t, `INSERT INTO reconciliations (scope, completed_at) VALUES ('members', ?) ON CONFLICT (scope) DO UPDATE SET completed_at = excluded.completed_at`, at.Unix())
	s.completed.Store(&at)
}

func (s *Store) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := s.db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func (s *Store) invite(t *testing.T, guest, organization string) {
	t.Helper()
	s.exec(t, `INSERT INTO guests VALUES (?, ?, 0) ON CONFLICT DO NOTHING`, guest, guest+"@example.com")
	s.exec(t, `INSERT INTO memberships VALUES (?, ?, ?, 'member', ?, 1)`, guest+"@"+organization, guest, organization, t0.Add(time.Hour).Unix())
}

func (s *Store) publish(t *testing.T, a projection.App, k projection.Kind, organization, key string) {
	t.Helper()
	s.exec(t, `INSERT INTO projections VALUES (?, ?, ?, ?, ?, ?, 0)`, string(k), key, string(a), organization, "hash-"+key, `{"title":"`+key+`"}`)
}

func TestOpenTwice(t *testing.T) {
	dir := t.TempDir()
	s := opened(t, dir)
	s.invite(t, "anna", "acme")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = opened(t, dir)
	if s.Format() != 2 {
		t.Fatalf("format %d", s.Format())
	}
	if err := s.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enter(t.Context(), "anna", "acme"); err != nil {
		t.Fatalf("the data did not survive: %v", err)
	}
	st, err := os.Stat(filepath.Join(dir, filesDir))
	if err != nil || st.Mode().Perm() != ownerOnly {
		t.Fatalf("files directory %v, %v", st, err)
	}
}

func TestOpenRefusals(t *testing.T) {
	for _, c := range []struct {
		name  string
		spoil string
		face  face.Face
		want  string
	}{
		{"another face's volume", "", face.Partner, "belongs to the client face"},
		{"a newer format", "PRAGMA user_version = 99", face.Client, "format 99, this version knows 2"},
		{"another program's database", "PRAGMA application_id = 7", face.Client, "not a portal's"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			s := opened(t, dir)
			if c.spoil != "" {
				s.exec(t, c.spoil)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			_, err := Open(t.Context(), dir, c.face)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error with %q", err, c.want)
			}
		})
	}
}

// TestFailedMigration: a step that fails leaves the format and the data of
// the step before it.
func TestFailedMigration(t *testing.T) {
	first := &fstest.MapFile{Data: []byte(`CREATE TABLE installation (id INTEGER PRIMARY KEY, face TEXT, created_at INTEGER);`)}
	steps := fstest.MapFS{"migrations/0001_a.sql": first}
	dir := t.TempDir()
	s, err := openWith(t.Context(), dir, face.Client, steps)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	steps["migrations/0002_b.sql"] = &fstest.MapFile{Data: []byte(`CREATE TABLE half (id INTEGER); SELECT nonsense;`)}
	if _, err := openWith(t.Context(), dir, face.Client, steps); err == nil || !strings.Contains(err.Error(), "migration 2") {
		t.Fatalf("got %v", err)
	}
	steps["migrations/0002_b.sql"] = &fstest.MapFile{Data: []byte(`CREATE TABLE half (id INTEGER);`)}
	if s, err = openWith(t.Context(), dir, face.Client, steps); err != nil {
		t.Fatalf("the failed step left something behind: %v", err)
	}
	if s.Format() != 2 {
		t.Fatalf("format %d", s.Format())
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	steps["migrations/0004_d.sql"] = first
	if _, err := openWith(t.Context(), dir, face.Client, steps); err == nil || !strings.Contains(err.Error(), "number 3 is expected") {
		t.Fatalf("a gap in the numbers: %v", err)
	}
}

// TestIsolation: every pair of a guest and an organization sees its own
// records and nothing of another's, whatever the guest asks for.
func TestIsolation(t *testing.T) {
	s := opened(t, t.TempDir())
	s.invite(t, "anna", "acme")
	s.invite(t, "boris", "bridgewell")
	s.publish(t, projection.CRM, projection.Document, "acme", "plan")
	s.publish(t, projection.CRM, projection.Document, "bridgewell", "prices")

	for guest, c := range map[string]struct{ own, ownKey, other, otherKey string }{
		"anna":  {"acme", "plan", "bridgewell", "prices"},
		"boris": {"bridgewell", "prices", "acme", "plan"},
	} {
		p, err := s.Enter(t.Context(), guest, c.own)
		if err != nil || p.Organization() != c.own {
			t.Fatalf("%s cannot enter %s: %v", guest, c.own, err)
		}
		if body, err := p.Projection(t.Context(), projection.Document, c.ownKey); err != nil || !bytes.Contains(body, []byte(c.ownKey)) {
			t.Errorf("%s reads %s: %s, %v", guest, c.ownKey, body, err)
		}
		for _, k := range []projection.Kind{projection.Document, projection.Message} {
			if body, err := p.Projection(t.Context(), k, c.otherKey); !errors.Is(err, ErrNotFound) {
				t.Errorf("%s reads %s of %s: %s, %v", guest, c.otherKey, c.other, body, err)
			}
		}
		for _, organization := range []string{c.other, "", "nobody", "%"} {
			if _, err := s.Enter(t.Context(), guest, organization); !errors.Is(err, ErrNotFound) {
				t.Errorf("%s enters %q: %v", guest, organization, err)
			}
		}
	}
}

// TestMembershipEnds: whatever closes a membership, an open space stops on
// the next read and nobody enters again.
func TestMembershipEnds(t *testing.T) {
	const id = "anna@acme"
	for name, end := range map[string]func(t *testing.T, s *Store){
		"expired": func(t *testing.T, s *Store) {
			t.Helper()
			s.now = func() time.Time { return t0.Add(time.Hour) }
			s.reconciled(t, t0.Add(time.Hour))
		},
		"revoked": func(t *testing.T, s *Store) {
			t.Helper()
			s.exec(t, `INSERT INTO revocations VALUES (?, 1, 0)`, id)
		},
		"deleted": func(t *testing.T, s *Store) {
			t.Helper()
			s.exec(t, `DELETE FROM guests WHERE id = 'anna'`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := opened(t, t.TempDir())
			s.invite(t, "anna", "acme")
			s.publish(t, projection.CRM, projection.Document, "acme", "plan")
			p, err := s.Enter(t.Context(), "anna", "acme")
			if err != nil {
				t.Fatal(err)
			}
			end(t, s)
			if _, err := p.Projection(t.Context(), projection.Document, "plan"); !errors.Is(err, ErrNotFound) {
				t.Errorf("the open space reads on: %v", err)
			}
			if _, err := s.Enter(t.Context(), "anna", "acme"); !errors.Is(err, ErrNotFound) {
				t.Errorf("the guest enters again: %v", err)
			}
		})
	}
}

// TestRevocationVersion: a new invitation has a higher version and opens
// what the revocation closed; the old one arriving late does not.
func TestRevocationVersion(t *testing.T) {
	s := opened(t, t.TempDir())
	s.invite(t, "anna", "acme")
	s.exec(t, `INSERT INTO revocations VALUES ('anna@acme', 4, 0)`)
	for version, want := range map[int]error{3: ErrNotFound, 4: ErrNotFound, 5: nil} {
		s.exec(t, `UPDATE memberships SET version = ?`, version)
		if _, err := s.Enter(t.Context(), "anna", "acme"); !errors.Is(err, want) {
			t.Errorf("version %d: %v, want %v", version, err, want)
		}
	}
}

// TestZeroSpace: a space that no membership made reads nothing.
func TestZeroSpace(t *testing.T) {
	var none *Space
	for _, p := range []*Space{none, {}, {organization: "acme"}} {
		if _, err := p.Projection(t.Context(), projection.Document, "plan"); !errors.Is(err, ErrNotFound) {
			t.Errorf("got %v", err)
		}
	}
}

func TestInventory(t *testing.T) {
	s := opened(t, t.TempDir())
	s.publish(t, projection.CRM, projection.Document, "acme", "b")
	s.publish(t, projection.CRM, projection.Document, "bridgewell", "a")
	s.publish(t, projection.Finance, projection.Invoice, "acme", "i")
	got, err := s.Inventory(t.Context(), projection.CRM, projection.Document)
	if err != nil || !slices.Equal(got, []Entry{{"a", "hash-a"}, {"b", "hash-b"}}) {
		t.Errorf("inventory %v, %v", got, err)
	}
	// An application sees only what it wrote.
	if got, err := s.Inventory(t.Context(), projection.CRM, projection.Invoice); err != nil || len(got) != 0 {
		t.Errorf("inventory %v, %v", got, err)
	}
}

// TestDeletedLeavesNoTrace: the text of a deleted projection is in none of
// the database's files.
func TestDeletedLeavesNoTrace(t *testing.T) {
	const mark = "MARK-4f1d"
	dir := t.TempDir()
	s := opened(t, dir)
	s.publish(t, projection.CRM, projection.Document, "acme", mark)
	s.exec(t, `PRAGMA wal_checkpoint(TRUNCATE)`)
	if !holds(t, dir, mark) {
		t.Fatal("the test does not see the text before the deletion")
	}
	s.exec(t, `DELETE FROM projections`)
	s.exec(t, `PRAGMA wal_checkpoint(TRUNCATE)`)
	if holds(t, dir, mark) {
		t.Fatal("the deleted text is still in a file")
	}
}

func holds(t *testing.T, dir, mark string) bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, databaseFile+"*"))
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(files, func(name string) bool {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return bytes.Contains(raw, []byte(mark))
	})
}

// TestNoRawDatabase: nothing outside the package can get hold of the
// database or of the files directory, and only the listed methods exist, so
// a new way to read data is a decision seen in review.
func TestNoRawDatabase(t *testing.T) {
	want := map[string][]string{
		"Store": {
			"Close", "Enter", "Format", "Fresh", "Inventory", "Invitation", "MayEnter", "Members", "NewCode", "Ping", "Published",
			"Reconcile", "Revocations", "Revoke", "Sent", "Session", "SignIn", "SignOut", "Space", "Spaces", "Standing", "Tidy",
		},
		"Space": {"Organization", "Profile", "Projection"},
	}
	for _, typ := range []reflect.Type{reflect.TypeFor[*Store](), reflect.TypeFor[*Space]()} {
		name := typ.Elem().Name()
		var methods []string
		for m := range typ.Methods() {
			methods = append(methods, m.Name)
		}
		if !slices.Equal(methods, want[name]) {
			t.Errorf("%s has the methods %v, want %v", name, methods, want[name])
		}
		for f := range typ.Elem().Fields() {
			if f.IsExported() {
				t.Errorf("%s.%s is exported", name, f.Name)
			}
		}
	}
}

func TestCancelled(t *testing.T) {
	s := opened(t, t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Enter(ctx, "anna", "acme"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("a failure looks like an answer: %v", err)
	}
}
