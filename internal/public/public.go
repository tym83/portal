// Package public serves guests: the pages, their files and the brand. It
// has no way to the database but a Space (package store) and none to the
// internal listener's routes, which answer here as any unknown address.
package public

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"

	"github.com/aenix-io/aemarket/pkg/platform/brand"
	"github.com/aenix-io/aemarket/pkg/platform/problem"

	"github.com/tym83/portal/internal/face"
)

// Right is what a guest needs for an operation.
type Right string

// Anyone is an operation that needs no sign-in: it shows only what is the
// same for every visitor.
const Anyone Right = "anyone"

// Member is an operation on one organization's space: the guest of the
// session needs an open membership there.
const Member Right = "member"

// brandResource is what the brand's routes touch.
const brandResource = "brand"

// sessionResource is what the sign-in routes touch.
const sessionResource = "session"

// Route is one operation of the portal. The table names what each needs and
// touches, so a test can go through all of them.
type Route struct {
	Name     string
	Pattern  string
	Right    Right
	Resource string
	// Faces are the faces that have the operation; a process of another
	// face does not know its address.
	Faces  []face.Face
	Handle http.HandlerFunc
}

// Config is what the guests' listener works with.
type Config struct {
	Face   face.Face
	Origin string
	HTTPS  bool
	Brand  *brand.Brand
	// UI is the built interface of this face: index.html and assets/.
	UI fs.FS
	// Ping reports whether the data can be read.
	Ping func(context.Context) error
	// Guests is the data behind the sign-in.
	Guests Guests
	// Letters sends the codes; without a mail server it is nil, and nobody
	// can sign in.
	Letters Letters
	// Proxies are our own proxies: only behind them is X-Forwarded-For
	// believed.
	Proxies []netip.Prefix
	Log     *slog.Logger
}

type server struct {
	Config
	pages  map[string][]byte
	assets map[string][]byte
}

// New is the handler of the guests' listener.
func New(c Config) (http.Handler, error) {
	s := &server{Config: c}
	if c.Brand == nil || c.Ping == nil || c.Guests == nil || c.Log == nil {
		return nil, errors.New("the guests' listener needs a brand, the data and a log")
	}
	var err error
	if s.pages, err = renderPages(c); err != nil {
		return nil, err
	}
	if s.assets, err = readAssets(c.UI); err != nil {
		return nil, err
	}
	return s.wrap(mux(s.Routes(), c.Face, s.notFound)), nil
}

// mux registers the routes of one face.
func mux(routes []Route, f face.Face, notFound http.HandlerFunc) *http.ServeMux {
	m := http.NewServeMux()
	for _, r := range routes {
		if slices.Contains(r.Faces, f) {
			m.HandleFunc(r.Pattern, r.Handle)
		}
	}
	m.HandleFunc("/", notFound)
	return m
}

// Routes is the table of operations.
func (s *server) Routes() []Route {
	return []Route{
		{"page.home", "GET /{$}", Anyone, "page", face.All, s.home},
		{"page.workspace", "GET /w/{organization}", Anyone, "page", face.All, s.workspace},
		{"page.asset", "GET /assets/{file}", Anyone, "asset", face.All, s.asset},
		{"brand.style", "GET /brand/style.css", Anyone, brandResource, face.All, s.style},
		{"brand.logo", "GET /brand/logo/{theme}", Anyone, brandResource, face.All, s.logo},
		{"brand.icon", "GET /brand/icon", Anyone, brandResource, face.All, s.icon},
		{"session.read", "GET /api/session", Anyone, sessionResource, face.All, s.session},
		{"session.code", "POST /api/sign-in/code", Anyone, sessionResource, face.All, s.requestCode},
		{"session.start", "POST /api/sign-in", Anyone, sessionResource, face.All, s.signIn},
		{"session.end", "POST /api/sign-out", Anyone, sessionResource, face.All, s.signOut},
		{"organization.now", "GET /api/w/{organization}/now", Member, "organization", face.All, s.member(s.now)},
		{"health.live", "GET /healthz", Anyone, "health", face.All, s.live},
		{"health.ready", "GET /readyz", Anyone, "health", face.All, s.ready},
	}
}

func (s *server) live(w http.ResponseWriter, r *http.Request) { s.text(w, r, http.StatusOK, "ok") }

func (s *server) ready(w http.ResponseWriter, r *http.Request) {
	if err := s.Ping(r.Context()); err != nil {
		s.Log.ErrorContext(r.Context(), "not ready", "error", err)
		s.text(w, r, http.StatusServiceUnavailable, "the data cannot be read")
		return
	}
	s.text(w, r, http.StatusOK, "ok")
}

func (s *server) text(w http.ResponseWriter, r *http.Request, status int, body string) {
	s.write(w, r, answer{status, "text/plain; charset=utf-8", []byte(body + "\n")})
}

type answer struct {
	status      int
	contentType string
	body        []byte
}

func (s *server) write(w http.ResponseWriter, r *http.Request, a answer) {
	w.Header().Set("Content-Type", a.contentType)
	w.WriteHeader(a.status)
	if _, err := w.Write(a.body); err != nil {
		s.Log.DebugContext(r.Context(), "the visitor went away", "error", err)
	}
}

// notFound answers every address the face does not have, those of the other
// face, the internal ones and /mcp included, in the same way.
func (s *server) notFound(w http.ResponseWriter, r *http.Request) {
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && acceptsHTML(r) {
		s.page(w, r, http.StatusNotFound)
		return
	}
	problem.Write(w, http.StatusNotFound, "notFound", "There is no such page.")
}
