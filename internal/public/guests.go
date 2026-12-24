package public

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/mail"
	"github.com/aenix-io/aemarket/pkg/platform/problem"

	"github.com/tym83/portal/internal/letters"
	"github.com/tym83/portal/internal/store"
)

// Guests is what the guests' handlers may do with the data: sign somebody
// in and out, and open a space, through which everything else is read.
type Guests interface {
	Fresh(ctx context.Context) error
	NewCode(ctx context.Context, b store.Browser, email string) (string, error)
	SignIn(ctx context.Context, b store.Browser, code, previous string) (string, error)
	Sessions
}

// Sessions finds who is signed in and what they may enter.
type Sessions interface {
	Session(ctx context.Context, secret string) (store.Guest, error)
	SignOut(ctx context.Context, secret string) error
	Spaces(ctx context.Context, g store.Guest) ([]*store.Space, error)
	Space(ctx context.Context, g store.Guest, organization string) (*store.Space, error)
}

// Letters queues a sign-in code for the mail.
type Letters interface {
	SendCode(c letters.Code)
}

// The states of a visitor.
const (
	stateAnonymous   = "anonymous"
	stateGuest       = "guest"
	stateUnavailable = "unavailable"
)

type session struct {
	State         string         `json:"state"`
	Email         string         `json:"email"`
	Organizations []organization `json:"organizations"`
}

type organization struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// secret is the session's cookie of a request, "" without one.
func (s *server) secret(r *http.Request) string {
	c, err := r.Cookie(s.Face.SessionCookieName())
	if err != nil {
		return ""
	}
	return c.Value
}

// open refuses while the list of guests is out of date, or while there is
// no mail server to send a code through.
func (s *server) open(ctx context.Context) error {
	if s.Letters == nil {
		return store.ErrOutOfDate
	}
	return s.Guests.Fresh(ctx) //nolint:wrapcheck // the store's errors are told apart by refuse
}

// session tells a page who is looking at it. It is never an error to be
// nobody, so a page asks this first.
func (s *server) session(w http.ResponseWriter, r *http.Request) {
	x, err := s.sessionOf(r.Context(), s.secret(r))
	if err != nil {
		s.refuse(w, r, err)
		return
	}
	problem.JSON(w, http.StatusOK, x)
}

func (s *server) sessionOf(ctx context.Context, secret string) (session, error) {
	x := session{State: stateAnonymous, Organizations: []organization{}}
	err := s.open(ctx)
	if errors.Is(err, store.ErrOutOfDate) {
		x.State = stateUnavailable
		return x, nil
	}
	if err != nil {
		return x, err
	}
	g, err := s.Guests.Session(ctx, secret)
	if errors.Is(err, store.ErrNotFound) {
		return x, nil
	}
	if err != nil {
		return x, err //nolint:wrapcheck // the store's errors are told apart by refuse
	}
	spaces, err := s.Guests.Spaces(ctx, g)
	if err != nil {
		return x, err //nolint:wrapcheck // the store's errors are told apart by refuse
	}
	x.State, x.Email = stateGuest, g.Email
	for _, p := range spaces {
		profile, err := p.Profile(ctx)
		if err != nil {
			return x, err //nolint:wrapcheck // the store's errors are told apart by refuse
		}
		x.Organizations = append(x.Organizations, organization{p.Organization(), profile.Organization.Name})
	}
	return x, nil
}

// browser recognizes a visitor's browser by its cookie; a new one gets it
// with the answer.
func (s *server) browser(w http.ResponseWriter, r *http.Request) store.Browser {
	b := store.Browser{Network: network(r, s.Proxies)}
	if c, err := r.Cookie(s.Face.BrowserCookieName()); err == nil && len(c.Value) >= len(store.NewSecret()) {
		b.Secret = c.Value
		return b
	}
	b.Secret = store.NewSecret()
	http.SetCookie(w, s.Face.BrowserCookie(b.Secret))
	return b
}

// requestCode answers every address alike, a guest's or not: with the same
// words, after the same work. Whether there is somebody to write to is
// found out after the answer, by whoever sends the letters.
func (s *server) requestCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
		Lang  string `json:"lang"`
	}
	if !s.body(w, r, &in) {
		return
	}
	if err := s.open(r.Context()); err != nil {
		s.refuse(w, r, err)
		return
	}
	email, ok := mail.Normalize(in.Email)
	if !ok {
		problem.Write(w, http.StatusUnprocessableEntity, "badAddress", "This is not a mail address.")
		return
	}
	code, err := s.Guests.NewCode(r.Context(), s.browser(w, r), email)
	if err != nil {
		s.refuse(w, r, err)
		return
	}
	problem.JSON(w, http.StatusAccepted, struct {
		Minutes int `json:"minutes"`
	}{int(store.CodeLife / time.Minute)})
	if err := http.NewResponseController(w).Flush(); err != nil {
		s.Log.DebugContext(r.Context(), "the answer was not flushed", "error", err)
	}
	s.Letters.SendCode(letters.Code{Email: email, Code: code, Lang: in.Lang})
}

func (s *server) signIn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !s.body(w, r, &in) {
		return
	}
	if err := s.open(r.Context()); err != nil {
		s.refuse(w, r, err)
		return
	}
	code := strings.Map(digits, in.Code)
	if len(code) != store.CodeDigits {
		problem.Write(w, http.StatusUnprocessableEntity, "badCode", "The code has eight digits.")
		return
	}
	secret, err := s.Guests.SignIn(r.Context(), s.browser(w, r), code, s.secret(r))
	if err != nil {
		s.refuse(w, r, err)
		return
	}
	x, err := s.sessionOf(r.Context(), secret)
	if err != nil {
		s.refuse(w, r, err)
		return
	}
	http.SetCookie(w, s.Face.SessionCookie(secret))
	problem.JSON(w, http.StatusOK, x)
}

// digits drops what people put between the groups of a code.
func digits(r rune) rune {
	if r == ' ' || r == '-' || r == '\u00a0' {
		return -1
	}
	return r
}

func (s *server) signOut(w http.ResponseWriter, r *http.Request) {
	if err := s.Guests.SignOut(r.Context(), s.secret(r)); err != nil {
		s.refuse(w, r, err)
		return
	}
	http.SetCookie(w, s.Face.SessionCookie(""))
	problem.JSON(w, http.StatusOK, struct{}{})
}

// member opens the space named in the address for the guest of the session.
// It is the only way for a handler to a guest's data.
func (s *server) member(next func(http.ResponseWriter, *http.Request, *store.Space)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := s.space(r)
		if err != nil {
			s.refuse(w, r, err)
			return
		}
		next(w, r, p)
	}
}

var errSignedOut = errors.New("nobody is signed in")

func (s *server) space(r *http.Request) (*store.Space, error) {
	if err := s.open(r.Context()); err != nil {
		return nil, err
	}
	g, err := s.Guests.Session(r.Context(), s.secret(r))
	if errors.Is(err, store.ErrNotFound) {
		return nil, errSignedOut
	}
	if err != nil {
		return nil, err //nolint:wrapcheck // the store's errors are told apart by refuse
	}
	return s.Guests.Space(r.Context(), g, r.PathValue("organization")) //nolint:wrapcheck // the store's errors are told apart by refuse
}

// now is the first screen of an organization. What is needed from the guest
// and what changed come with the records of the next versions.
func (s *server) now(w http.ResponseWriter, r *http.Request, p *store.Space) {
	x, err := p.Profile(r.Context())
	if err != nil {
		s.refuse(w, r, err)
		return
	}
	type contact struct {
		Name  string `json:"name"`
		Title string `json:"title"`
		Email string `json:"email"`
	}
	problem.JSON(w, http.StatusOK, struct {
		Organization string  `json:"organization"`
		Guest        string  `json:"guest"`
		Contact      contact `json:"contact"`
	}{x.Organization.Name, x.Member.Name, contact{x.Organization.ContactName, x.Organization.ContactTitle, x.Organization.ContactEmail}})
}

// workspace is the page of an organization. A visitor who is not signed in
// gets the page with the sign-in at every address, there or not; a guest
// gets "not found" for an organization that is not theirs.
func (s *server) workspace(w http.ResponseWriter, r *http.Request) {
	_, err := s.space(r)
	switch {
	case err == nil, errors.Is(err, errSignedOut):
		s.page(w, r, http.StatusOK)
	case errors.Is(err, store.ErrNotFound):
		s.notFound(w, r)
	case errors.Is(err, store.ErrOutOfDate):
		s.page(w, r, http.StatusServiceUnavailable)
	default:
		s.refuse(w, r, err)
	}
}

// body reads a request strictly.
func (s *server) body(w http.ResponseWriter, r *http.Request, into any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		s.Log.DebugContext(r.Context(), "a request does not read", "error", err)
		problem.Write(w, http.StatusBadRequest, "badJSON", "The request does not read.")
		return false
	}
	return true
}

// refuse answers an error of the store in words for a guest.
func (s *server) refuse(w http.ResponseWriter, r *http.Request, err error) {
	var often *store.TooOftenError
	switch {
	case errors.As(err, &often):
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(often.Wait.Seconds()))))
		problem.Write(w, http.StatusTooManyRequests, "tooOften", "Too many requests. Try again a little later.")
	case errors.Is(err, store.ErrWrongCode):
		problem.Write(w, http.StatusForbidden, "wrongCode", "The code is wrong.")
	case errors.Is(err, store.ErrNoCode):
		problem.Write(w, http.StatusGone, "noCode", "This code does not work any more. Ask for a new one.")
	case errors.Is(err, errSignedOut):
		problem.Write(w, http.StatusUnauthorized, "signedOut", "Sign in first.")
	case errors.Is(err, store.ErrOutOfDate):
		problem.Write(w, http.StatusServiceUnavailable, "unavailable", "The portal is not available right now. Try again in a few minutes.")
	case errors.Is(err, store.ErrNotFound):
		problem.Write(w, http.StatusNotFound, "notFound", "There is no such page.")
	default:
		s.Log.ErrorContext(r.Context(), "a request failed", "route", r.Pattern, "error", err)
		problem.Write(w, http.StatusInternalServerError, "internal", "Something went wrong on our side. Try again.")
	}
}
