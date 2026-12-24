package intake

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/problem"

	"github.com/tym83/portal/internal/projection"
	"github.com/tym83/portal/internal/store"
)

// maxDelivery bounds a reconciliation: some ten thousand guests.
const maxDelivery = 8 << 20

// The codes an application tells the refusals of a reconciliation by.
const (
	codeOtherBase  = "otherBase"
	codeRevoked    = "revoked"
	codeIncomplete = "incomplete"
	codeBadRecord  = "badRecord"
)

// guests lets only the application through that keeps the memberships.
func (s *server) guests(next func(http.ResponseWriter, *http.Request, projection.App)) http.HandlerFunc {
	return s.as(func(w http.ResponseWriter, r *http.Request, app projection.App) {
		if !projection.Allowed(app, s.face, projection.Member) {
			problem.Write(w, http.StatusForbidden, "kindNotAllowed", "This application does not keep the guests.")
			return
		}
		next(w, r, app)
	})
}

type standing struct {
	Mark        string `json:"mark"`
	Revision    int64  `json:"revision"`
	CompletedAt string `json:"completed_at"`
}

func (s *server) standing(w http.ResponseWriter, r *http.Request, _ projection.App) {
	at, err := s.data.Standing(r.Context())
	if err != nil {
		s.failed(w, r, err)
		return
	}
	problem.JSON(w, http.StatusOK, standing{at.Mark, at.Revision, stamp(at.CompletedAt)})
}

type member struct {
	Key      string `json:"key"`
	Hash     string `json:"hash"`
	Version  int64  `json:"version"`
	JoinedAt string `json:"joined_at"`
}

func (s *server) members(w http.ResponseWriter, r *http.Request, _ projection.App) {
	list, err := s.data.Members(r.Context())
	if err != nil {
		s.failed(w, r, err)
		return
	}
	out := make([]member, len(list))
	for i, x := range list {
		out[i] = member{x.Key, x.Hash, x.Version, stamp(x.JoinedAt)}
	}
	problem.JSON(w, http.StatusOK, out)
}

type revocation struct {
	Membership string `json:"membership"`
	Version    int64  `json:"version"`
}

func (s *server) revocations(w http.ResponseWriter, r *http.Request, _ projection.App) {
	list, err := s.data.Revocations(r.Context())
	if err != nil {
		s.failed(w, r, err)
		return
	}
	out := make([]revocation, len(list))
	for i, x := range list {
		out[i] = revocation(x)
	}
	problem.JSON(w, http.StatusOK, out)
}

// revoke closes a membership. The answer comes after the guest is out: the
// application tells an employee "closed" on the strength of it.
func (s *server) revoke(w http.ResponseWriter, r *http.Request, _ projection.App) {
	var in revocation
	if !read(w, r, &in) {
		return
	}
	if err := s.data.Revoke(r.Context(), store.Revocation(in)); err != nil {
		s.failed(w, r, err)
		return
	}
	s.log.InfoContext(r.Context(), "an access was closed", "membership", in.Membership)
	problem.JSON(w, http.StatusOK, in)
}

// published answers with a record as its owner wrote it.
func (s *server) published(w http.ResponseWriter, r *http.Request, app projection.App) {
	kind := projection.Kind(r.PathValue("kind"))
	if !projection.Allowed(app, s.face, kind) {
		refuseKind(w)
		return
	}
	body, err := s.data.Published(r.Context(), app, kind, r.PathValue("key"))
	if err != nil {
		s.failed(w, r, err)
		return
	}
	problem.JSON(w, http.StatusOK, json.RawMessage(body))
}

type delivery struct {
	Base     string                     `json:"base"`
	Mark     string                     `json:"mark"`
	Revision int64                      `json:"revision"`
	Put      []record                   `json:"put"`
	Remove   []removal                  `json:"remove"`
	Expect   map[projection.Kind]string `json:"expect"`
}

type record struct {
	Kind         projection.Kind `json:"kind"`
	Key          string          `json:"key"`
	Organization string          `json:"organization"`
	Version      int64           `json:"version"`
	Hash         string          `json:"hash"`
	Record       json.RawMessage `json:"record"`
}

type removal struct {
	Kind    projection.Kind `json:"kind"`
	Key     string          `json:"key"`
	Version int64           `json:"version"`
}

func (s *server) reconcile(w http.ResponseWriter, r *http.Request, app projection.App) {
	var in delivery
	if !read(w, r, &in) {
		return
	}
	d := store.Delivery{Base: in.Base, Mark: in.Mark, Revision: in.Revision, Expect: in.Expect}
	for _, x := range in.Put {
		if !projection.Allowed(app, s.face, x.Kind) {
			refuseKind(w)
			return
		}
		d.Put = append(d.Put, store.Record{Kind: x.Kind, Key: x.Key, Organization: x.Organization, Version: x.Version, Hash: x.Hash, Body: x.Record})
	}
	for _, x := range in.Remove {
		if !projection.Allowed(app, s.face, x.Kind) {
			refuseKind(w)
			return
		}
		d.Remove = append(d.Remove, store.Removal(x))
	}
	refused, err := s.data.Reconcile(r.Context(), app, d)
	if err != nil {
		s.failed(w, r, err)
		return
	}
	if len(d.Put)+len(d.Remove) > 0 {
		s.log.InfoContext(r.Context(), "reconciled", "revision", d.Revision, "written", len(d.Put)-len(refused), "removed", len(d.Remove))
	}
	at, err := s.data.Standing(r.Context())
	if err != nil {
		s.failed(w, r, err)
		return
	}
	out := reconciled{standing{at.Mark, at.Revision, stamp(at.CompletedAt)}, make([]refusal, len(refused))}
	for i, x := range refused {
		out.Refused[i] = refusal(x)
		s.log.WarnContext(r.Context(), "a record was refused", "kind", x.Kind, "key", x.Key, "reason", x.Reason)
	}
	problem.JSON(w, http.StatusOK, out)
}

// reconciled answers a delivery: where it left the portal, and the records
// that were left out of it.
type reconciled struct {
	standing
	Refused []refusal `json:"refused"`
}

type refusal struct {
	Kind   projection.Kind `json:"kind"`
	Key    string          `json:"key"`
	Reason string          `json:"reason"`
}

func refuseKind(w http.ResponseWriter) {
	problem.Write(w, http.StatusForbidden, "kindNotAllowed", "This application does not publish this kind of record here.")
}

// read reads a request strictly.
func read(w http.ResponseWriter, r *http.Request, into any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDelivery))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		problem.Write(w, http.StatusBadRequest, "badJSON", "The request does not read: "+err.Error())
		return false
	}
	return true
}

// failed answers a refusal of the store. The reason goes back to the
// application, which wrote the record, and holds no value of it.
func (s *server) failed(w http.ResponseWriter, r *http.Request, err error) {
	for _, x := range []struct {
		is     error
		status int
		code   string
	}{
		{store.ErrOtherBase, http.StatusConflict, codeOtherBase},
		{store.ErrRevoked, http.StatusConflict, codeRevoked},
		{store.ErrIncomplete, http.StatusConflict, codeIncomplete},
		{store.ErrBadRecord, http.StatusUnprocessableEntity, codeBadRecord},
		{store.ErrNotFound, http.StatusNotFound, "notFound"},
	} {
		if errors.Is(err, x.is) {
			problem.Write(w, x.status, x.code, err.Error())
			return
		}
	}
	s.log.ErrorContext(r.Context(), "an internal request failed", "route", r.Pattern, "error", err)
	problem.Write(w, http.StatusInternalServerError, "internal", "The portal could not do this.")
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
