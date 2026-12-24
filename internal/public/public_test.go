package public

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/aenix-io/aemarket/pkg/platform/brand"

	"github.com/tym83/portal/internal/face"
)

const origin = "https://clients.example.com"

func ui() fstest.MapFS {
	return fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html>\n" + langMark + "<head>" + headMark + `<script type="module" src="/assets/main.js"></script></head></html>`)},
		"assets/main-1a2b.js":  {Data: []byte("export {}")},
		"assets/main-1a2b.css": {Data: []byte("body{}")},
	}
}

func config(f face.Face) Config {
	return Config{
		Face: f, Origin: origin, HTTPS: true, Brand: brand.Default(), UI: ui(),
		Ping: func(context.Context) error { return nil }, Guests: nobody{}, Log: slog.New(slog.DiscardHandler),
	}
}

func handler(t *testing.T, c Config) http.Handler {
	t.Helper()
	h, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func do(t *testing.T, h http.Handler, method, target string, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, target, http.NoBody)
	for pair := range slices.Chunk(headers, 2) {
		r.Header.Set(pair[0], pair[1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const htmlPage = "text/html,application/xhtml+xml"

func TestHome(t *testing.T) {
	for _, c := range []struct {
		face         face.Face
		accept, lang string
		title        string
	}{
		{face.Client, "ru-RU,ru;q=0.9,en;q=0.8", "ru", "Портал клиента"},
		{face.Client, "de", "en", "Client portal"},
		{face.Partner, "", "en", "Partner portal"},
		{face.Partner, "ru", "ru", "Портал партнёра"},
	} {
		w := do(t, handler(t, config(c.face)), http.MethodGet, "/", "Accept", htmlPage, "Accept-Language", c.accept)
		body := w.Body.String()
		if w.Code != http.StatusOK || !strings.Contains(body, "<title>"+c.title+"</title>") || !strings.Contains(body, `<html lang="`+c.lang+`">`) {
			t.Errorf("%s in %q: %d\n%s", c.face, c.accept, w.Code, body)
		}
		if !strings.Contains(body, `"face":"`+string(c.face)+`"`) || strings.Contains(body, headMark) {
			t.Errorf("the page of %s is not filled in:\n%s", c.face, body)
		}
	}
}

// TestBrandCannotEscape: a name from the brand file stays text.
func TestBrandCannotEscape(t *testing.T) {
	path := filepath.Join(t.TempDir(), "brand.yaml")
	if err := os.WriteFile(path, []byte("company: '</script><b>&'\nnames: {client-portal: {en: '</title><script>x'}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := config(face.Client)
	var err error
	if c.Brand, err = brand.Load(path); err != nil {
		t.Fatal(err)
	}
	body := do(t, handler(t, c), http.MethodGet, "/").Body.String()
	if n := strings.Count(body, "<script"); n != 2 || strings.Contains(body, "<b>") {
		t.Fatalf("%d scripts in\n%s", n, body)
	}
}

func TestBrandRoutes(t *testing.T) {
	h := handler(t, config(face.Client))
	style := do(t, h, http.MethodGet, "/brand/style.css").Body.String()
	for _, want := range []string{"--accent: " + brand.DefaultAccentLight, "--accent: " + brand.DefaultAccentDark, "prefers-color-scheme: dark"} {
		if !strings.Contains(style, want) {
			t.Errorf("no %q in %s", want, style)
		}
	}
	if w := do(t, h, http.MethodGet, "/brand/icon"); w.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(w.Body.String(), brand.DefaultAccentLight) {
		t.Errorf("icon: %v %s", w.Header(), w.Body)
	}
	if w := do(t, h, http.MethodGet, "/brand/logo/light"); w.Code != http.StatusNotFound {
		t.Errorf("a logo nobody set: %d", w.Code)
	}

	c := config(face.Client)
	c.Brand = brand.Default()
	c.Brand.LogoLight = &brand.Image{Type: "image/svg+xml", Data: []byte("<svg/>")}
	h = handler(t, c)
	for path, code := range map[string]int{"/brand/logo/light": 200, "/brand/logo/dark": 200, "/brand/logo/other": 404} {
		if w := do(t, h, http.MethodGet, path); w.Code != code {
			t.Errorf("%s: %d, want %d", path, w.Code, code)
		}
	}
	if p := do(t, h, http.MethodGet, "/brand/logo/light").Header().Get("Content-Security-Policy"); !strings.Contains(p, "sandbox") {
		t.Errorf("a script in the logo may run: %q", p)
	}
}

// TestSecurityHeaders: every answer carries them, a refusal and an unknown
// address included.
func TestSecurityHeaders(t *testing.T) {
	h := handler(t, config(face.Client))
	want := map[string]string{
		"Content-Security-Policy": policy, "X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY",
		"Referrer-Policy": "same-origin", "Strict-Transport-Security": "max-age=31536000", "X-Robots-Tag": "noindex, nofollow",
		"Cross-Origin-Opener-Policy": "same-origin", "Cache-Control": "no-store",
	}
	for _, w := range []*httptest.ResponseRecorder{
		do(t, h, http.MethodGet, "/"), do(t, h, http.MethodGet, "/nowhere", "Accept", htmlPage),
		do(t, h, http.MethodPost, "/"), do(t, h, http.MethodGet, "/healthz"),
	} {
		for k, v := range want {
			if got := w.Header().Get(k); got != v {
				t.Errorf("%s = %q, want %q", k, got, v)
			}
		}
	}
	for _, weak := range []string{"unsafe-inline", "unsafe-eval", "*", "http:", "data:"} {
		if strings.Contains(policy, weak) {
			t.Errorf("the policy allows %s", weak)
		}
	}
	c := config(face.Client)
	c.HTTPS = false
	if v := do(t, handler(t, c), http.MethodGet, "/").Header().Get("Strict-Transport-Security"); v != "" {
		t.Errorf("a trial over HTTP pins HTTPS: %q", v)
	}
}

// TestUnknownAddresses: the internal routes, the assistant's address and
// those of a sign-in token do not exist here, and nothing tells them from
// an address that never was.
func TestUnknownAddresses(t *testing.T) {
	h := handler(t, config(face.Client))
	reference := do(t, h, http.MethodGet, "/no-such-page", "Accept", htmlPage)
	for _, path := range []string{
		"/internal/v1/status", "/internal/v1/projections/document", "/internal/", "/mcp", "/oauth/token",
		"/.well-known/oauth-authorization-server", "/w/acme/", "/assets/../index.html", "/assets/none.js", "/index.html",
	} {
		w := do(t, h, http.MethodGet, path, "Accept", htmlPage)
		if w.Code == http.StatusTemporaryRedirect && path == "/assets/../index.html" {
			w = do(t, h, http.MethodGet, w.Header().Get("Location"), "Accept", htmlPage)
		}
		if w.Code != http.StatusNotFound || w.Body.String() != reference.Body.String() {
			t.Errorf("%s: %d", path, w.Code)
		}
		if w := do(t, h, http.MethodPost, path, "Origin", origin); w.Code == http.StatusOK {
			t.Errorf("POST %s: %d", path, w.Code)
		}
	}
	if w := do(t, h, http.MethodGet, "/api/none"); w.Code != http.StatusNotFound || w.Header().Get("Content-Type") != "application/problem+json" {
		t.Errorf("a program gets %d %s", w.Code, w.Header().Get("Content-Type"))
	}
}

// TestRoutes: every operation declares what it needs, and a process knows
// only the operations of its face.
func TestRoutes(t *testing.T) {
	s := &server{Config: config(face.Client)}
	seen := map[string]bool{}
	for _, r := range s.Routes() {
		if r.Name == "" || seen[r.Name] || r.Right == "" || r.Resource == "" || len(r.Faces) == 0 || r.Handle == nil {
			t.Errorf("the route %q (%s) is not described", r.Name, r.Pattern)
		}
		seen[r.Name] = true
	}
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	routes := []Route{
		{"clients", "GET /clients", Anyone, "test", []face.Face{face.Client}, ok},
		{"partners", "GET /partners", Anyone, "test", []face.Face{face.Partner}, ok},
	}
	for f, want := range map[face.Face]map[string]int{
		face.Client:  {"/clients": 200, "/partners": 404},
		face.Partner: {"/clients": 404, "/partners": 200},
	} {
		m := mux(routes, f, http.NotFound)
		for path, code := range want {
			if w := do(t, m, http.MethodGet, path); w.Code != code {
				t.Errorf("%s on the %s face: %d, want %d", path, f, w.Code, code)
			}
		}
	}
}

func TestAssets(t *testing.T) {
	h := handler(t, config(face.Client))
	w := do(t, h, http.MethodGet, "/assets/main-1a2b.js")
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("asset: %d %v", w.Code, w.Header())
	}
	if w := do(t, h, http.MethodGet, "/assets/main-1a2b.css"); !strings.HasPrefix(w.Header().Get("Content-Type"), "text/css") {
		t.Errorf("style: %v", w.Header())
	}
}

// TestWritesNeedOrigin: a change is accepted only from the portal's page.
func TestWritesNeedOrigin(t *testing.T) {
	s := &server{Config: config(face.Client)}
	h := s.wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	for _, c := range []struct {
		method, origin string
		code           int
	}{
		{http.MethodGet, "", 200},
		{http.MethodPost, origin, 200},
		{http.MethodPost, "", 403},
		{http.MethodPost, "null", 403},
		{http.MethodPost, "https://evil.example", 403},
		{http.MethodPost, origin + ".evil.example", 403},
		{http.MethodDelete, "http://clients.example.com", 403},
	} {
		if w := do(t, h, c.method, "/", "Origin", c.origin); w.Code != c.code {
			t.Errorf("%s from %q: %d, want %d", c.method, c.origin, w.Code, c.code)
		}
	}
	// A token is an assistant's: it decides nothing for a guest.
	if w := do(t, h, http.MethodPost, "/", "Origin", origin, "Authorization", "Bearer token"); w.Code != http.StatusForbidden {
		t.Errorf("a change with a token: %d", w.Code)
	}
}

func TestHealth(t *testing.T) {
	c := config(face.Client)
	if w := do(t, handler(t, c), http.MethodGet, "/readyz"); w.Code != http.StatusOK {
		t.Errorf("ready: %d", w.Code)
	}
	c.Ping = func(context.Context) error { return errors.New("disk gone at /secret/path") }
	h := handler(t, c)
	if w := do(t, h, http.MethodGet, "/readyz"); w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "secret") {
		t.Errorf("not ready: %d %s", w.Code, w.Body)
	}
	if w := do(t, h, http.MethodGet, "/healthz"); w.Code != http.StatusOK {
		t.Errorf("alive: %d", w.Code)
	}
}

func TestPanicAndLimits(t *testing.T) {
	s := &server{Config: config(face.Client)}
	var log strings.Builder
	s.Log = slog.New(slog.NewTextHandler(&log, nil))
	w := do(t, s.wrap(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { _ = strings.Split(r.URL.Path, "/")[len(r.URL.Path)] })), http.MethodGet, "/w/acme/plan?code=12345678")
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "out of range") {
		t.Errorf("after a panic: %d %s", w.Code, w.Body)
	}
	if strings.Contains(log.String(), "acme") || strings.Contains(log.String(), "12345678") {
		t.Errorf("the log has the address: %s", &log)
	}
	h := s.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		}
	}))
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(strings.Repeat("x", maxBody+1)))
	r.Header.Set("Origin", origin)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("a large body: %d", rec.Code)
	}
}

func TestNotBuilt(t *testing.T) {
	c := config(face.Client)
	c.UI = fstest.MapFS{}
	if _, err := New(c); err == nil || !strings.Contains(err.Error(), "make web") {
		t.Errorf("got %v", err)
	}
	c.UI = fstest.MapFS{"index.html": {Data: []byte("<html></html>")}}
	if _, err := New(c); err == nil || !strings.Contains(err.Error(), headMark) {
		t.Errorf("got %v", err)
	}
	if _, err := New(Config{}); err == nil {
		t.Error("an empty configuration passed")
	}
}
