package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tym83/portal/internal/config"
	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/keys"
	"github.com/tym83/portal/internal/projection"
)

func none(string) string { return "" }

func TestCommands(t *testing.T) {
	var out, errs bytes.Buffer
	if err := run(t.Context(), []string{"key", "--face=client", "--app=crm"}, none, &out, &errs); err != nil {
		t.Fatal(err)
	}
	dir := fstest.MapFS{"crm.current": {Data: out.Bytes()}}
	if _, err := keys.Open(face.Client, dir); err != nil {
		t.Errorf("the printed key is refused: %v", err)
	}
	out.Reset()
	if err := run(t.Context(), []string{"version"}, none, &out, &errs); err != nil || out.String() != "dev\n" {
		t.Errorf("version: %q, %v", &out, err)
	}
	for _, args := range [][]string{{}, {"key", "--face=client"}, {"key", "--app=crm"}, {"--face=client"}} {
		if err := run(t.Context(), args, none, &out, &errs); err == nil {
			t.Errorf("%q passed", args)
		}
	}
}

// freePort is an address nobody listens on.
func freePort(t *testing.T) string {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().String()
}

// installation writes a key and a certificate and returns the settings, the
// key and a client that trusts the certificate.
func installation(t *testing.T) (c config.Config, key string, client *http.Client) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	key = keys.New(face.Client, projection.CRM)
	must(os.WriteFile(filepath.Join(dir, "crm.current"), []byte(key), 0o600))
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(err)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &private.PublicKey, private)
	must(err)
	raw, err := x509.MarshalPKCS8PrivateKey(private)
	must(err)
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	must(os.WriteFile(filepath.Join(dir, "tls.crt"), cert, 0o600))
	must(os.WriteFile(filepath.Join(dir, "tls.key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw}), 0o600))
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(cert)
	client = &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS13}}}
	return config.Config{
		Face: face.Client, Origin: "https://clients.example.com", Listen: freePort(t), InternalListen: freePort(t),
		DataDir: filepath.Join(dir, "data"), KeysDir: dir, TLSDir: dir,
	}, key, client
}

// TestServe runs the whole process: the internal routes answer on their own
// port with the key and are unknown on the guests' one even with it.
func TestServe(t *testing.T) {
	c, key, client := installation(t)
	ui := fstest.MapFS{"index.html": {Data: []byte(`<html lang="en"><!--portal:head--></html>`)}}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan error, 1)
	go func() { ended <- serve(ctx, c, ui, slog.New(slog.DiscardHandler)) }()

	get := func(url string) (int, string) {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+key)
		resp, err := client.Do(r)
		if err != nil {
			return 0, err.Error()
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(body)
	}
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for deadline := time.Now().Add(10 * time.Second); ; <-tick.C {
		if code, body := get("http://" + c.Listen + "/readyz"); code == http.StatusOK {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("the portal did not start: %s", body)
		}
	}
	const status = "/internal/v1/status"
	if code, body := get("https://" + c.InternalListen + status); code != http.StatusOK || !strings.Contains(body, `"app":"crm"`) {
		t.Errorf("the internal listener: %d %s", code, body)
	}
	if code, _ := get("http://" + c.Listen + status); code != http.StatusNotFound {
		t.Errorf("the internal route on the guests' port: %d", code)
	}
	if code, body := get("https://" + c.InternalListen + "/"); code != http.StatusNotFound || strings.Contains(body, "<html") {
		t.Errorf("a page on the internal port: %d %s", code, body)
	}
	stop()
	if err := <-ended; err != nil {
		t.Errorf("stopped with %v", err)
	}
}

func TestServeRefusals(t *testing.T) {
	good, _, _ := installation(t)
	ui := fstest.MapFS{"index.html": {Data: []byte(`<html lang="en"><!--portal:head--></html>`)}}
	for name, spoil := range map[string]func(*config.Config){
		"brand file":      func(c *config.Config) { c.BrandFile = "/nowhere/brand.yaml" },
		"PORTAL_KEYS_DIR": func(c *config.Config) { c.KeysDir = t.TempDir() },
		"PORTAL_TLS_DIR":  func(c *config.Config) { c.TLSDir = t.TempDir() },
		"listen":          func(c *config.Config) { c.Listen = "256.0.0.1:1" },
	} {
		c := good
		spoil(&c)
		if err := serve(t.Context(), c, ui, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("got %v, want an error about %q", err, name)
		}
	}
}
