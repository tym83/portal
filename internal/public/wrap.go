package public

import (
	"net/http"
	"runtime/debug"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/authn"
	"github.com/aenix-io/aemarket/pkg/platform/problem"
)

// policy lets a page load only what the portal itself serves. Scripts
// written into a page do not run, the page cannot be framed, and a string
// cannot become a script or markup in the browser.
const policy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; connect-src 'self'; " +
	"form-action 'self'; base-uri 'none'; frame-ancestors 'none'; require-trusted-types-for 'script'; trusted-types 'none'"

// maxBody is the largest request body; an operation that takes files will
// set its own limit.
const maxBody = 1 << 20

func (s *server) headers(h http.Header) {
	h.Set("Content-Security-Policy", policy)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	// same-origin rather than no-referrer: with the latter a browser sends
	// "Origin: null" with a form, and the check of writes would refuse it.
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=(), payment=(), usb=()")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Cache-Control", "no-store")
	if s.HTTPS {
		h.Set("Strict-Transport-Security", "max-age=31536000")
	}
}

type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// wrap adds what holds for every request: the headers, the check of writes,
// the limit of a body, a record in the log and an answer after a panic.
func (s *server) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w := &recorder{ResponseWriter: rw}
		defer s.finish(w, r, time.Now())
		s.headers(w.Header())
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		// Whatever a guest changes here is a decision of theirs, so it must
		// come from a page: never with a token, and only from our origin.
		if !reads(r.Method) && (!authn.FromBrowser(r) || r.Header.Get("Origin") != s.Origin) {
			problem.Write(w, http.StatusForbidden, "otherOrigin", "The request did not come from a page of this portal.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// finish is deferred by wrap. The log names the route, not the address: an
// address may name a customer.
func (s *server) finish(w *recorder, r *http.Request, start time.Time) {
	if e := recover(); e != nil {
		s.Log.ErrorContext(r.Context(), "the handler failed", "error", e, "stack", string(debug.Stack()))
		if w.status == 0 {
			problem.Write(w, http.StatusInternalServerError, "internal", "Something went wrong on our side. Try again.")
		}
	}
	s.Log.InfoContext(r.Context(), "request", "method", r.Method, "route", r.Pattern, "status", w.status, "ms", time.Since(start).Milliseconds())
}

func reads(method string) bool { return method == http.MethodGet || method == http.MethodHead }
