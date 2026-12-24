package public

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/letters"
	"github.com/tym83/portal/internal/store"
	"github.com/tym83/portal/internal/store/storetest"
)

// nobody is the data of the tests that do not sign in: a portal the CRM
// never reached.
type nobody struct{}

func (nobody) Fresh() error { return store.ErrOutOfDate }

func (nobody) NewCode(context.Context, store.Browser, string) (string, error) {
	return "", store.ErrOutOfDate
}

func (nobody) SignIn(context.Context, store.Browser, string, string) (string, error) {
	return "", store.ErrOutOfDate
}

func (nobody) Session(context.Context, string) (store.Guest, error) {
	return store.Guest{}, store.ErrOutOfDate
}

func (nobody) SignOut(context.Context, string) error { return nil }

func (nobody) Spaces(context.Context, store.Guest) ([]*store.Space, error) {
	return nil, store.ErrOutOfDate
}

func (nobody) Space(context.Context, store.Guest, string) (*store.Space, error) {
	return nil, store.ErrOutOfDate
}

// outbox keeps the codes that were handed over for sending.
type outbox struct{ codes chan letters.Code }

func (o outbox) SendCode(c letters.Code) { o.codes <- c }

// site is a portal over a real store.
type site struct {
	t   *testing.T
	s   *store.Store
	h   http.Handler
	out outbox
}

func newSite(t *testing.T, s *store.Store) *site {
	t.Helper()
	x := &site{t: t, s: s, out: outbox{make(chan letters.Code, 100)}}
	c := config(face.Client)
	c.Guests, c.Letters = s, x.out
	x.h = handler(t, c)
	return x
}

// visitor is a browser with its cookies.
type visitor struct {
	*site
	cookies map[string]string
	from    string
}

func (x *site) visitor() *visitor {
	return &visitor{site: x, cookies: map[string]string{}, from: "192.0.2.7:4000"}
}

func (v *visitor) send(method, path string, body any) *httptest.ResponseRecorder {
	v.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		v.t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(v.t.Context(), method, path, bytes.NewReader(raw))
	r.RemoteAddr = v.from
	if method != http.MethodGet {
		r.Header.Set("Origin", origin)
	}
	for name, value := range v.cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	}
	w := httptest.NewRecorder()
	v.h.ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(v.cookies, c.Name)
		} else {
			v.cookies[c.Name] = c.Value
		}
	}
	return w
}

func (v *visitor) get(path string) *httptest.ResponseRecorder {
	v.t.Helper()
	return v.send(http.MethodGet, path, nil)
}

func (v *visitor) post(path string, body any) *httptest.ResponseRecorder {
	v.t.Helper()
	return v.send(http.MethodPost, path, body)
}

type fields = map[string]any

// ask asks for a code and returns the one that was handed over for sending.
func (v *visitor) ask(email string) string {
	v.t.Helper()
	if w := v.post("/api/sign-in/code", fields{"email": email, "lang": "en"}); w.Code != http.StatusAccepted {
		v.t.Fatalf("asking for a code: %d %s", w.Code, w.Body)
	}
	return (<-v.out.codes).Code
}

func (v *visitor) signIn(email string) {
	v.t.Helper()
	if w := v.post("/api/sign-in", fields{"code": v.ask(email)}); w.Code != http.StatusOK {
		v.t.Fatalf("signing in: %d %s", w.Code, w.Body)
	}
}

func expect(t *testing.T, what string, w *httptest.ResponseRecorder, code int, want string) {
	t.Helper()
	if w.Code != code || !strings.Contains(w.Body.String(), want) {
		t.Errorf("%s: %d %s, want %d with %s", what, w.Code, w.Body, code, want)
	}
}

const now = "/api/w/" + storetest.Acme + "/now"

func TestGuest(t *testing.T) {
	x := newSite(t, storetest.TwoGuests(t, face.Client))
	anna := x.visitor()
	expect(t, "before the sign-in", anna.get("/api/session"), http.StatusOK, `"state":"anonymous"`)
	expect(t, "the screen before the sign-in", anna.get(now), http.StatusUnauthorized, "signedOut")
	code := anna.ask("  Anna@ACME.example ")
	w := anna.post("/api/sign-in", fields{"code": code[:4] + " " + code[4:]})
	expect(t, "the sign-in", w, http.StatusOK, `"organizations":[{"key":"acme-key","name":"Acme"}]`)
	expect(t, "the session", anna.get("/api/session"), http.StatusOK, `"email":"anna@acme.example"`)
	w = anna.get(now)
	expect(t, "the screen", w, http.StatusOK, `{"organization":"Acme","guest":"Anna","contact":{"name":"Vera Sales","title":"Account manager","email":"vera@seller.example"}}`)
	for _, inner := range []string{"m-anna", "phase", "sale", "hash", "version", "expires"} {
		if strings.Contains(w.Body.String(), inner) {
			t.Errorf("a service field reached the browser: %s in %s", inner, w.Body)
		}
	}
	if w := anna.get("/"); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/w/"+storetest.Acme || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("the first page of a guest: %d %v", w.Code, w.Header())
	}
	expect(t, "the sign-out", anna.post("/api/sign-out", fields{}), http.StatusOK, "{}")
	if _, still := anna.cookies[face.Client.SessionCookieName()]; still {
		t.Error("the sign-out left the cookie")
	}
	expect(t, "after the sign-out", anna.get(now), http.StatusUnauthorized, "signedOut")
}

// TestCookies: both cookies are for this host alone, and a sign-in always
// makes a new session, so one put into a browser beforehand is worth
// nothing.
func TestCookies(t *testing.T) {
	x := newSite(t, storetest.TwoGuests(t, face.Client))
	anna := x.visitor()
	const planted = "PLANTED-BY-SOMEBODY-ELSE"
	anna.cookies[face.Client.SessionCookieName()] = planted
	anna.cookies[face.Client.BrowserCookieName()] = "short"
	w := anna.post("/api/sign-in/code", fields{"email": storetest.Anna, "lang": "en"})
	seen := w.Result().Cookies()
	w = anna.post("/api/sign-in", fields{"code": (<-x.out.codes).Code})
	seen = append(seen, w.Result().Cookies()...)
	if len(seen) != 2 || seen[0].Name != "__Host-client_browser" || seen[1].Name != "__Host-client_session" {
		t.Fatalf("cookies %v", seen)
	}
	for _, c := range seen {
		if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" {
			t.Errorf("the cookie %s is %v", c.Name, c)
		}
		if c.Value == planted || len(c.Value) < 40 {
			t.Errorf("the cookie %s has the value %q", c.Name, c.Value)
		}
	}
	first := anna.cookies[face.Client.SessionCookieName()]
	anna.signIn(storetest.Anna)
	if anna.cookies[face.Client.SessionCookieName()] == first {
		t.Error("a second sign-in kept the session")
	}
}

// TestSameAnswer: for an address nobody invited every answer is the one a
// guest gets, down to the headers, up to a code that never comes.
func TestSameAnswer(t *testing.T) {
	x := newSite(t, storetest.TwoGuests(t, face.Client))
	type answer struct {
		code    int
		body    string
		headers http.Header
	}
	of := func(w *httptest.ResponseRecorder) answer {
		h := w.Header().Clone()
		for i, c := range h.Values("Set-Cookie") {
			name, _, _ := strings.Cut(c, "=")
			h["Set-Cookie"][i] = name
		}
		return answer{w.Code, w.Body.String(), h}
	}
	talk := func(email string) (all []answer) {
		v := x.visitor()
		v.from = "[2001:db8:" + map[string]string{storetest.Anna: "1", "stranger@nowhere.example": "2"}[email] + "::1]:4000"
		for range 4 { // the fourth is one too many
			all = append(all, of(v.post("/api/sign-in/code", fields{"email": email, "lang": "en"})))
		}
		for range 6 {
			all = append(all, of(v.post("/api/sign-in", fields{"code": "00000000"})))
		}
		return append(all, of(v.get("/api/session")))
	}
	guest, stranger := talk(storetest.Anna), talk("stranger@nowhere.example")
	for i := range guest {
		a, b := guest[i], stranger[i]
		if a.code != b.code || a.body != b.body || !headersEqual(a.headers, b.headers) {
			t.Errorf("answer %d tells them apart:\n%+v\n%+v", i, a, b)
		}
	}
	codes := []int{202, 202, 202, 429, 403, 403, 403, 403, 403, 410, 200}
	if got := func() (l []int) {
		for _, a := range guest {
			l = append(l, a.code)
		}
		return l
	}(); !slices.Equal(got, codes) {
		t.Errorf("the answers are %v, want %v", got, codes)
	}
}

// headersEqual compares headers; the time to wait may differ by a second,
// as the clock goes on.
func headersEqual(a, b http.Header) bool {
	for _, h := range []http.Header{a, b} {
		h.Del("Retry-After")
	}
	return len(a) == len(b) && !slices.ContainsFunc(slices.Collect(keysOf(a)), func(k string) bool { return !slices.Equal(a[k], b[k]) })
}

func keysOf(h http.Header) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range h {
			if !yield(k) {
				return
			}
		}
	}
}

// slow is a mail queue that shows when it was given a letter.
type slow struct {
	answered func() bool
	early    *bool
}

func (s slow) SendCode(letters.Code) { *s.early = !s.answered() }

// TestLetterAfterAnswer: the code is handed over for sending only when the
// answer is on its way, for every address.
func TestLetterAfterAnswer(t *testing.T) {
	for _, email := range []string{storetest.Anna, "stranger@nowhere.example"} {
		w := httptest.NewRecorder()
		early := true
		c := config(face.Client)
		c.Guests, c.Letters = storetest.TwoGuests(t, face.Client), slow{func() bool { return w.Flushed && w.Code == http.StatusAccepted }, &early}
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/sign-in/code", strings.NewReader(`{"email":"`+email+`","lang":"en"}`))
		r.Header.Set("Origin", origin)
		handler(t, c).ServeHTTP(w, r)
		if early {
			t.Errorf("%s: the letter was queued before the answer", email)
		}
	}
}

// TestSameTime measures the two answers. The work is the same, so the
// medians are close; the bound leaves room for a busy machine.
func TestSameTime(t *testing.T) {
	x := newSite(t, storetest.TwoGuests(t, face.Client))
	const rounds = 60
	took := map[bool][]time.Duration{}
	for i := range 2 * rounds {
		guest := i%2 == 0
		email := storetest.Anna
		if !guest {
			email = "stranger@nowhere.example"
		}
		v := x.visitor()
		v.from = netip.AddrPortFrom(netip.AddrFrom4([4]byte{198, 51, 100, byte(i)}), 1).String()
		start := time.Now()
		w := v.post("/api/sign-in/code", fields{"email": email, "lang": "en"})
		took[guest] = append(took[guest], time.Since(start))
		if w.Code == http.StatusAccepted {
			<-x.out.codes
		}
	}
	median := func(l []time.Duration) time.Duration { slices.Sort(l); return l[len(l)/2] }
	a, b := median(took[true]), median(took[false])
	if a > 3*b || b > 3*a {
		t.Errorf("a guest's address takes %s, another one %s", a, b)
	}
}

// TestRefusalsOfSignIn: what is wrong with a request, in words that give
// nothing away.
func TestRefusalsOfSignIn(t *testing.T) {
	x := newSite(t, storetest.TwoGuests(t, face.Client))
	v := x.visitor()
	for _, c := range []struct {
		name, path string
		body       any
		code       int
		want       string
	}{
		{"no address", "/api/sign-in/code", fields{"email": "anna", "lang": "en"}, 422, "badAddress"},
		{"two addresses", "/api/sign-in/code", fields{"email": "a@b.example, c@d.example", "lang": "en"}, 422, "badAddress"},
		{"a header in the address", "/api/sign-in/code", fields{"email": "a@b.example\r\nBcc: c@d.example", "lang": "en"}, 422, "badAddress"},
		{"an unknown field", "/api/sign-in/code", fields{"email": storetest.Anna, "admin": true}, 400, "badJSON"},
		{"a short code", "/api/sign-in", fields{"code": "1234"}, 422, "badCode"},
		{"a code nobody asked for", "/api/sign-in", fields{"code": "12345678"}, 410, "noCode"},
	} {
		expect(t, c.name, v.post(c.path, c.body), c.code, c.want)
	}
	for range 3 {
		v.ask(storetest.Boris)
	}
	w := v.post("/api/sign-in/code", fields{"email": storetest.Boris, "lang": "en"})
	expect(t, "a fourth code", w, http.StatusTooManyRequests, "tooOften")
	if w.Header().Get("Retry-After") == "" {
		t.Error("the refusal does not say when to come back")
	}
	if len(x.out.codes) != 0 {
		t.Error("a refused request sent a letter")
	}
	// A page of another site cannot ask for a code or sign somebody out.
	for _, path := range []string{"/api/sign-in/code", "/api/sign-in", "/api/sign-out"} {
		if w := do(t, x.h, http.MethodPost, path, "Origin", "https://evil.example"); w.Code != http.StatusForbidden {
			t.Errorf("%s from another site: %d", path, w.Code)
		}
	}
}

// TestTwoOrganizations goes through every route that names an
// organization, with the guests of two of them.
func TestTwoOrganizations(t *testing.T) {
	x := newSite(t, storetest.TwoGuests(t, face.Client))
	anna, boris := x.visitor(), x.visitor()
	anna.signIn(storetest.Anna)
	boris.signIn(storetest.Boris)
	s := &server{Config: config(face.Client)}
	checked := 0
	for _, route := range s.Routes() {
		if !strings.Contains(route.Pattern, "{organization}") {
			continue
		}
		checked++
		method, pattern, _ := strings.Cut(route.Pattern, " ")
		at := func(key string) string { return strings.Replace(pattern, "{organization}", key, 1) }
		for _, c := range []struct {
			guest      *visitor
			own, other string
		}{{anna, storetest.Acme, storetest.Bridgewell}, {boris, storetest.Bridgewell, storetest.Acme}} {
			if w := c.guest.send(method, at(c.own), fields{}); w.Code != http.StatusOK {
				t.Errorf("%s of their own: %d", route.Name, w.Code)
			}
			foreign, missing := c.guest.send(method, at(c.other), fields{}), c.guest.send(method, at("no-such-key"), fields{})
			if foreign.Code != http.StatusNotFound || foreign.Body.String() != missing.Body.String() || missing.Code != http.StatusNotFound {
				t.Errorf("%s: another organization gives %d, a missing one %d", route.Name, foreign.Code, missing.Code)
			}
		}
		if route.Right == Member {
			if w := x.visitor().send(method, at(storetest.Acme), fields{}); w.Code != http.StatusUnauthorized {
				t.Errorf("%s without a session: %d", route.Name, w.Code)
			}
		}
	}
	if checked == 0 {
		t.Error("no route names an organization")
	}
	// Whoever is not signed in gets the same page at every address.
	stranger := x.visitor()
	a, b := stranger.get("/w/"+storetest.Acme), stranger.get("/w/no-such-key")
	if a.Code != http.StatusOK || a.Code != b.Code || a.Body.String() != b.Body.String() {
		t.Errorf("a stranger learns which organization is there: %d and %d", a.Code, b.Code)
	}
}

// TestClosedWithOpenTab: closing an access stops the session at its next
// request.
func TestClosedWithOpenTab(t *testing.T) {
	x := newSite(t, storetest.TwoGuests(t, face.Client))
	anna, boris := x.visitor(), x.visitor()
	anna.signIn(storetest.Anna)
	boris.signIn(storetest.Boris)
	expect(t, "before", anna.get(now), http.StatusOK, "Acme")
	if err := x.s.Revoke(t.Context(), store.Revocation{Membership: storetest.AnnasMembership, Version: 2}); err != nil {
		t.Fatal(err)
	}
	expect(t, "after", anna.get(now), http.StatusUnauthorized, "signedOut")
	expect(t, "the session after", anna.get("/api/session"), http.StatusOK, `"state":"anonymous"`)
	expect(t, "another guest", boris.get("/api/w/"+storetest.Bridgewell+"/now"), http.StatusOK, "Bridgewell")
	v := x.visitor()
	expect(t, "a new code after the closing", v.post("/api/sign-in", fields{"code": v.ask(storetest.Anna)}), http.StatusForbidden, "wrongCode")
}

// late is a store whose list of guests went out of date.
type late struct{ *store.Store }

func (late) Fresh() error { return store.ErrOutOfDate }

// TestUnavailable: without a fresh list of guests, or without a mail
// server, nobody is let in, and the page says so.
func TestUnavailable(t *testing.T) {
	x := newSite(t, storetest.TwoGuests(t, face.Client))
	anna := x.visitor()
	anna.signIn(storetest.Anna)
	for name, change := range map[string]func(*Config){
		"out of date": func(c *Config) { c.Guests, c.Letters = late{x.s}, x.out },
		"no mail":     func(c *Config) { c.Guests = x.s },
	} {
		c := config(face.Client)
		change(&c)
		x.h = handler(t, c)
		expect(t, name+": the session", anna.get("/api/session"), http.StatusOK, `"state":"unavailable"`)
		expect(t, name+": the screen", anna.get(now), http.StatusServiceUnavailable, "unavailable")
		expect(t, name+": a code", anna.post("/api/sign-in/code", fields{"email": storetest.Anna, "lang": "en"}), http.StatusServiceUnavailable, "unavailable")
		expect(t, name+": the sign-in", anna.post("/api/sign-in", fields{"code": "12345678"}), http.StatusServiceUnavailable, "unavailable")
		expect(t, name+": the page", anna.get("/w/"+storetest.Acme), http.StatusServiceUnavailable, "<html")
		expect(t, name+": the first page", anna.get("/"), http.StatusOK, "<html")
	}
}

// TestLogNamesNobody: neither the address nor the code reaches the log.
func TestLogNamesNobody(t *testing.T) {
	x := newSite(t, storetest.TwoGuests(t, face.Client))
	var log bytes.Buffer
	c := config(face.Client)
	c.Guests, c.Letters, c.Log = x.s, x.out, logTo(&log)
	x.h = handler(t, c)
	v := x.visitor()
	code := v.ask(storetest.Anna)
	v.post("/api/sign-in", fields{"code": "00000000"})
	v.post("/api/sign-in", fields{"code": code})
	v.get(now)
	for _, bad := range []string{"anna", code, storetest.Acme, v.cookies[face.Client.SessionCookieName()]} {
		if strings.Contains(log.String(), bad) {
			t.Errorf("the log has %q:\n%s", bad, &log)
		}
	}
}

func TestNetwork(t *testing.T) {
	proxies := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	for _, c := range []struct {
		name, remote string
		forwarded    []string
		want         string
	}{
		{"a visitor", "192.0.2.7:1", nil, "192.0.2.7"},
		{"a visitor who claims to be another", "192.0.2.7:1", []string{"203.0.113.9"}, "192.0.2.7"},
		{"behind our proxy", "10.1.2.3:1", []string{"192.0.2.7"}, "192.0.2.7"},
		{"behind two of our proxies", "10.1.2.3:1", []string{"192.0.2.7, 10.9.9.9"}, "192.0.2.7"},
		{"a claim in front of the real address", "10.1.2.3:1", []string{"203.0.113.9, 192.0.2.7"}, "192.0.2.7"},
		{"a second header", "10.1.2.3:1", []string{"203.0.113.9", "192.0.2.7"}, "192.0.2.7"},
		{"nonsense", "10.1.2.3:1", []string{"192.0.2.7, x"}, "10.1.2.3"},
		{"nothing from our proxy", "10.1.2.3:1", nil, "10.1.2.3"},
		{"IPv6", "[2001:db8:1:2:3:4:5:6]:1", nil, "2001:db8:1:2::/64"},
		{"IPv6 behind our proxy", "10.1.2.3:1", []string{"2001:db8:1:2:ffff::1"}, "2001:db8:1:2::/64"},
		{"IPv4 written as IPv6", "[::ffff:192.0.2.7]:1", nil, "192.0.2.7"},
		{"no address", "pipe", nil, "unknown"},
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		r.RemoteAddr = c.remote
		for _, f := range c.forwarded {
			r.Header.Add("X-Forwarded-For", f)
		}
		if got := network(r, proxies); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func logTo(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug}))
}
