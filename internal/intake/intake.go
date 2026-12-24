// Package intake serves the internal listener, /internal/v1/, through which
// owner applications deliver projections. It has a port of its own, is
// never reachable at the guests' address, works over TLS and asks for the
// application's key at every request.
package intake

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/aenix-io/aemarket/pkg/platform/problem"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/projection"
	"github.com/tym83/portal/internal/store"
)

// Prefix is the path of the internal routes.
const Prefix = "/internal/v1/"

// Keys tells whose key a request carries.
type Keys interface {
	Match(given string) (projection.App, bool, error)
}

// Data is what an owner application may do with the store.
type Data interface {
	Publisher
	Guests
}

// Publisher is what every owner application does.
type Publisher interface {
	Inventory(ctx context.Context, a projection.App, k projection.Kind) ([]store.Entry, error)
	Published(ctx context.Context, a projection.App, k projection.Kind, key string) ([]byte, error)
	Format() int
}

// Guests is what the application does that keeps the memberships.
type Guests interface {
	Standing(ctx context.Context) (store.Standing, error)
	Members(ctx context.Context) ([]store.MemberEntry, error)
	Revocations(ctx context.Context) ([]store.Revocation, error)
	Reconcile(ctx context.Context, a projection.App, d store.Delivery) ([]store.Refusal, error)
	Revoke(ctx context.Context, r store.Revocation) error
}

type server struct {
	face face.Face
	keys Keys
	data Data
	log  *slog.Logger
}

// New is the handler of the internal listener.
func New(f face.Face, k Keys, d Data, log *slog.Logger) http.Handler {
	s := &server{face: f, keys: k, data: d, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+Prefix+"status", s.as(s.status))
	mux.HandleFunc("GET "+Prefix+"projections/{kind}", s.as(s.inventory))
	mux.HandleFunc("GET "+Prefix+"projections/{kind}/{key}", s.as(s.published))
	mux.HandleFunc("GET "+Prefix+"reconciliations", s.guests(s.standing))
	mux.HandleFunc("POST "+Prefix+"reconciliations", s.guests(s.reconcile))
	mux.HandleFunc("GET "+Prefix+"members", s.guests(s.members))
	mux.HandleFunc("GET "+Prefix+"revocations", s.guests(s.revocations))
	mux.HandleFunc("POST "+Prefix+"revocations", s.guests(s.revoke))
	mux.HandleFunc("/", s.as(func(w http.ResponseWriter, _ *http.Request, _ projection.App) {
		problem.Write(w, http.StatusNotFound, "notFound", "There is no such address.")
	}))
	return mux
}

// as finds the application behind a request. Without a key even the list of
// addresses stays unknown.
func (s *server) as(next func(http.ResponseWriter, *http.Request, projection.App)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		app, ok, err := s.keys.Match(key)
		if err != nil {
			s.log.ErrorContext(r.Context(), "a key file is broken", "error", err)
		}
		if !ok {
			s.log.WarnContext(r.Context(), "internal request refused", "remote", r.RemoteAddr)
			w.Header().Set("WWW-Authenticate", "Bearer")
			problem.Write(w, http.StatusUnauthorized, "badKey", "The key is missing or not one of this portal's.")
			return
		}
		next(w, r, app)
	}
}

func (s *server) status(w http.ResponseWriter, _ *http.Request, app projection.App) {
	problem.JSON(w, http.StatusOK, struct {
		Face   face.Face         `json:"face"`
		App    projection.App    `json:"app"`
		Kinds  []projection.Kind `json:"kinds"`
		Format int               `json:"format"`
	}{s.face, app, projection.Kinds(app, s.face), s.data.Format()})
}

func (s *server) inventory(w http.ResponseWriter, r *http.Request, app projection.App) {
	kind := projection.Kind(r.PathValue("kind"))
	if !projection.Allowed(app, s.face, kind) {
		refuseKind(w)
		return
	}
	list, err := s.data.Inventory(r.Context(), app, kind)
	if err != nil {
		s.log.ErrorContext(r.Context(), "inventory failed", "error", err)
		problem.Write(w, http.StatusInternalServerError, "internal", "The list could not be read.")
		return
	}
	problem.JSON(w, http.StatusOK, list)
}
