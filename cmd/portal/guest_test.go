package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/mail/smtptest"

	"github.com/tym83/portal/internal/store"
	"github.com/tym83/portal/internal/store/storetest"
)

// portal is a running process with a mail server and a CRM beside it.
type portal struct {
	t      *testing.T
	origin string
	inner  string
	key    string
	crm    *http.Client
	mail   *smtptest.Server
}

func start(t *testing.T) *portal {
	t.Helper()
	c, key, client := installation(t)
	server := smtptest.New(t)
	c.Origin, c.Mail, c.MailFrom = "https://"+c.Listen, server.Config(), "portal@fernhill.example"
	ui := fstest.MapFS{"index.html": {Data: []byte(`<html lang="en"><!--portal:head--></html>`)}}
	ctx, stop := context.WithCancel(context.WithoutCancel(t.Context()))
	ended := make(chan error, 1)
	go func() { ended <- serve(ctx, c, ui, slog.New(slog.DiscardHandler)) }()
	t.Cleanup(func() {
		stop()
		if err := <-ended; err != nil {
			t.Errorf("stopped with %v", err)
		}
	})
	return &portal{t: t, origin: "http://" + c.Listen, inner: "https://" + c.InternalListen + "/internal/v1/", key: key, crm: client, mail: server}
}

// until asks again until the answer is right.
func until(t *testing.T, what string, right func() bool) {
	t.Helper()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for deadline := time.Now().Add(20 * time.Second); !right(); <-tick.C {
		if time.Now().After(deadline) {
			t.Fatalf("waited in vain: %s", what)
		}
	}
}

func (p *portal) call(client *http.Client, method, address string, body any, headers map[string]string) (int, string) {
	p.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		p.t.Fatal(err)
	}
	r, err := http.NewRequestWithContext(p.t.Context(), method, address, bytes.NewReader(raw))
	if err != nil {
		p.t.Fatal(err)
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	resp, err := client.Do(r)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		p.t.Fatal(err)
	}
	return resp.StatusCode, string(out)
}

func (p *portal) asCRM(method, path string, body any) (int, string) {
	p.t.Helper()
	return p.call(p.crm, method, p.inner+path, body, map[string]string{"Authorization": "Bearer " + p.key})
}

// deliver sends the records the way the CRM does.
func (p *portal) deliver(records ...store.Record) {
	p.t.Helper()
	type object = map[string]any
	put := []object{}
	for _, r := range records {
		put = append(put, object{"kind": r.Kind, "key": r.Key, "organization": r.Organization, "version": r.Version, "hash": r.Hash, "record": json.RawMessage(r.Body)})
	}
	d := object{"base": "", "mark": "first", "revision": 1, "put": put, "remove": []object{}, "expect": storetest.Digests(records)}
	until(p.t, "the portal takes the list of guests", func() bool {
		code, _ := p.asCRM(http.MethodPost, "reconciliations", d)
		return code == http.StatusOK
	})
}

// jar keeps the cookies as a browser at the portal's own HTTPS address
// does; the test itself talks to the port behind the ingress.
type jar struct {
	*cookiejar.Jar
	at *url.URL
}

func (j jar) SetCookies(_ *url.URL, c []*http.Cookie) { j.Jar.SetCookies(j.at, c) }
func (j jar) Cookies(*url.URL) []*http.Cookie         { return j.Jar.Cookies(j.at) }

func (p *portal) browser() func(method, path string, body any) (int, string) {
	p.t.Helper()
	at, err := url.Parse(strings.Replace(p.origin, "http:", "https:", 1))
	if err != nil {
		p.t.Fatal(err)
	}
	cookies, err := cookiejar.New(nil)
	if err != nil {
		p.t.Fatal(err)
	}
	client := &http.Client{Jar: jar{cookies, at}, Timeout: 10 * time.Second}
	return func(method, path string, body any) (int, string) {
		return p.call(client, method, p.origin+path, body, map[string]string{"Origin": at.String()})
	}
}

// letters are the mails to an address whose text has a match.
func (p *portal) letters(to string, match *regexp.Regexp) []string {
	var found []string
	for _, m := range p.mail.Mails() {
		if x := match.FindString(m.Data); m.To == to && x != "" {
			found = append(found, x)
		}
	}
	return found
}

var (
	anyCode    = regexp.MustCompile(`\b\d{4} \d{4}\b`)
	invitation = regexp.MustCompile(`invites you to`)
)

// TestGuestSignsIn runs the whole process with a mail server: the invited
// person gets the invitation and the code and sees their screen; closing
// the access ends the session at the next request; nobody else gets a
// letter.
func TestGuestSignsIn(t *testing.T) {
	p := start(t)
	p.deliver(storetest.Organization(t, storetest.Acme, "Acme"), storetest.Member(t, storetest.AnnasMembership, storetest.Acme, "Anna", storetest.Anna))
	until(t, "the invitation", func() bool { return len(p.letters(storetest.Anna, invitation)) == 1 })

	anna, stranger := p.browser(), p.browser()
	const nobody = "stranger@nowhere.example"
	for _, x := range []struct {
		visitor func(string, string, any) (int, string)
		email   string
	}{{stranger, nobody}, {anna, storetest.Anna}} {
		if code, body := x.visitor(http.MethodPost, "/api/sign-in/code", map[string]string{"email": x.email, "lang": "en"}); code != http.StatusAccepted {
			t.Fatalf("%s: %d %s", x.email, code, body)
		}
	}
	until(t, "the code", func() bool { return len(p.letters(storetest.Anna, anyCode)) == 1 })
	code := p.letters(storetest.Anna, anyCode)[0]
	if status, body := stranger(http.MethodPost, "/api/sign-in", map[string]string{"code": code}); status != http.StatusForbidden {
		t.Errorf("Anna's code in another browser: %d %s", status, body)
	}
	if status, body := anna(http.MethodPost, "/api/sign-in", map[string]string{"code": code}); status != http.StatusOK {
		t.Fatalf("the sign-in: %d %s", status, body)
	}
	const now = "/api/w/" + storetest.Acme + "/now"
	if status, body := anna(http.MethodGet, now, nil); status != http.StatusOK || !strings.Contains(body, "Vera Sales") {
		t.Fatalf("the screen: %d %s", status, body)
	}
	if status, body := p.asCRM(http.MethodPost, "revocations", map[string]any{"membership": storetest.AnnasMembership, "version": 2}); status != http.StatusOK {
		t.Fatalf("the closing: %d %s", status, body)
	}
	if status, body := anna(http.MethodGet, now, nil); status != http.StatusUnauthorized {
		t.Errorf("after the closing: %d %s", status, body)
	}
	for _, m := range p.mail.Mails() {
		if m.To != storetest.Anna {
			t.Errorf("a letter went to %s", m.To)
		}
	}
	if status, _ := p.call(p.crm, http.MethodPost, p.origin+"/internal/v1/revocations", map[string]any{}, map[string]string{"Authorization": "Bearer " + p.key}); status != http.StatusForbidden && status != http.StatusNotFound {
		t.Errorf("the internal route at the guests' address: %d", status)
	}
}
