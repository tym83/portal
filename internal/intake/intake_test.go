package intake_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/intake"
	"github.com/tym83/portal/internal/keys"
	"github.com/tym83/portal/internal/projection"
	"github.com/tym83/portal/internal/store"
)

var quiet = slog.New(slog.DiscardHandler)

func file(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }

// serve is the internal handler of a face over an empty store.
func serve(t *testing.T, f face.Face, dir fstest.MapFS) http.Handler {
	t.Helper()
	ring, err := keys.Open(f, dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(t.Context(), t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return intake.New(f, ring, s, quiet)
}

func get(t *testing.T, h http.Handler, path, authorization string) (int, string) {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody)
	if authorization != "" {
		r.Header.Set("Authorization", authorization)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code, strings.TrimSpace(w.Body.String())
}

func TestKeys(t *testing.T) {
	crm, finance := keys.New(face.Client, projection.CRM), keys.New(face.Client, projection.Finance)
	partner := keys.New(face.Partner, projection.CRM)
	client := serve(t, face.Client, fstest.MapFS{"crm.current": file(crm), "finance.current": file(finance)})
	partners := serve(t, face.Partner, fstest.MapFS{"crm.current": file(partner)})
	const status, documents, invoices = "/internal/v1/status", "/internal/v1/projections/document", "/internal/v1/projections/invoice"
	for _, c := range []struct {
		name    string
		handler http.Handler
		path    string
		auth    string
		code    int
		body    string
	}{
		{"the CRM", client, status, "Bearer " + crm, http.StatusOK, `{"face":"client","app":"crm","kinds":["organization","member","document","request","message"],"format":2}`},
		{"finance", client, status, "Bearer " + finance, http.StatusOK, `{"face":"client","app":"finance","kinds":["invoice"],"format":2}`},
		{"the CRM's own kind", client, documents, "Bearer " + crm, http.StatusOK, `[]`},
		{"finance's own kind", client, invoices, "Bearer " + finance, http.StatusOK, `[]`},
		{"the CRM asks for invoices", client, invoices, "Bearer " + crm, http.StatusForbidden, "kindNotAllowed"},
		{"finance asks for documents", client, documents, "Bearer " + finance, http.StatusForbidden, "kindNotAllowed"},
		{"a kind of the other face", client, "/internal/v1/projections/registration", "Bearer " + crm, http.StatusForbidden, "kindNotAllowed"},
		{"no key", client, status, "", http.StatusUnauthorized, "badKey"},
		{"a wrong key", client, status, "Bearer " + keys.New(face.Client, projection.CRM), http.StatusUnauthorized, "badKey"},
		{"another scheme", client, status, "Basic " + crm, http.StatusUnauthorized, "badKey"},
		{"the client face's key on the partner face", partners, status, "Bearer " + crm, http.StatusUnauthorized, "badKey"},
		{"the partner face's key on the client face", client, status, "Bearer " + partner, http.StatusUnauthorized, "badKey"},
		{"an unknown address without a key", client, "/internal/v1/other", "", http.StatusUnauthorized, "badKey"},
		{"an unknown address", client, "/internal/v1/other", "Bearer " + crm, http.StatusNotFound, "notFound"},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, body := get(t, c.handler, c.path, c.auth)
			if code != c.code || !strings.Contains(body, c.body) {
				t.Errorf("%d %s, want %d with %s", code, body, c.code, c.body)
			}
		})
	}
}

// TestRotation: both keys work while a key is replaced and the old one
// stops afterwards.
func TestRotation(t *testing.T) {
	const path = "/internal/v1/status"
	old, fresh := keys.New(face.Client, projection.CRM), keys.New(face.Client, projection.CRM)
	dir := fstest.MapFS{"crm.current": file(old), "crm.next": file(fresh)}
	h := serve(t, face.Client, dir)
	for _, k := range []string{old, fresh} {
		if code, _ := get(t, h, path, "Bearer "+k); code != http.StatusOK {
			t.Errorf("a key was refused during the replacement: %d", code)
		}
	}
	dir["crm.current"] = file(fresh)
	delete(dir, "crm.next")
	if code, _ := get(t, h, path, "Bearer "+old); code != http.StatusUnauthorized {
		t.Errorf("the old key still works: %d", code)
	}
	if code, _ := get(t, h, path, "Bearer "+fresh); code != http.StatusOK {
		t.Errorf("the new key stopped: %d", code)
	}
}

// certificate writes a self-signed certificate for localhost and returns
// the pool that trusts it.
func certificate(t *testing.T, dir string, at time.Time) *x509.CertPool {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(at.UnixNano()), Subject: pkix.Name{CommonName: "portal"}, DNSNames: []string{"localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	for name, block := range map[string]*pem.Block{"tls.key": {Type: "PRIVATE KEY", Bytes: private}, "tls.crt": {Type: "CERTIFICATE", Bytes: der}} {
		raw := pem.EncodeToMemory(block)
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filepath.Join(dir, name), at, at); err != nil {
			t.Fatal(err)
		}
		pool.AppendCertsFromPEM(raw)
	}
	return pool
}

// TestTLS: a client that verifies the certificate reaches the listener, one
// that does not trust it and one without TLS do not; a renewed certificate
// is served without a restart.
func TestTLS(t *testing.T) {
	dir := t.TempDir()
	first := certificate(t, dir, time.Now().Add(-time.Minute))
	cert, err := intake.OpenCertificate(dir, quiet)
	if err != nil {
		t.Fatal(err)
	}
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{
		ReadHeaderTimeout: time.Second, ErrorLog: slog.NewLogLogger(slog.DiscardHandler, slog.LevelError),
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "reached") }),
	}
	go func() { _ = srv.Serve(tls.NewListener(l, cert.Config())) }()
	t.Cleanup(func() { _ = srv.Close() })
	_, port, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	call := func(scheme string, pool *x509.CertPool) (string, error) {
		transport := &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS13}}
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, scheme+"://localhost:"+port, http.NoBody)
		if err != nil {
			return "", err
		}
		resp, err := (&http.Client{Transport: transport, Timeout: 5 * time.Second}).Do(r)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		return string(raw), err
	}
	if got, err := call("https", first); err != nil || got != "reached" {
		t.Fatalf("a client that trusts the certificate: %q, %v", got, err)
	}
	if _, err := call("https", x509.NewCertPool()); err == nil {
		t.Fatal("a client that does not trust the certificate got through")
	}
	if got, err := call("http", nil); err == nil && got == "reached" {
		t.Fatal("the listener answered without TLS")
	}
	second := certificate(t, dir, time.Now())
	if got, err := call("https", second); err != nil || got != "reached" {
		t.Fatalf("the renewed certificate is not served: %q, %v", got, err)
	}
	// A broken file on the disk does not stop the listener.
	if err := os.WriteFile(filepath.Join(dir, "tls.crt"), []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := call("https", second); err != nil || got != "reached" {
		t.Fatalf("a broken file stopped the listener: %q, %v", got, err)
	}
	if _, err := intake.OpenCertificate(dir, quiet); err == nil {
		t.Fatal("a broken certificate passed at the start")
	}
}
