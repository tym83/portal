package letters

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/brand"
	"github.com/aenix-io/aemarket/pkg/platform/mail"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/projection"
	"github.com/tym83/portal/internal/store"
)

// post is a mail server that fails as many times as it is told.
type post struct {
	mu    sync.Mutex
	fail  int
	err   error
	calls int
	sent  []mail.Message
}

func (p *post) Send(_ context.Context, m mail.Message) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	if p.fail > 0 {
		p.fail--
		return "", p.err
	}
	p.sent = append(p.sent, m)
	return "<id>", nil
}

// guests is one invited address and the invitations that wait.
type guests struct {
	letters []store.Letter
	noted   []string
}

func (g *guests) MayEnter(_ context.Context, email string) (bool, error) {
	if email == "late@acme.example" {
		return false, store.ErrOutOfDate
	}
	return email == "anna@acme.example", nil
}

func (g *guests) Invitation(context.Context) (store.Letter, error) {
	if len(g.letters) == 0 {
		return store.Letter{}, store.ErrNotFound
	}
	x := g.letters[0]
	g.letters = g.letters[1:]
	return x, nil
}

func (g *guests) Sent(_ context.Context, membership string) error {
	g.noted = append(g.noted, membership)
	return nil
}

const origin = "https://clients.example.com"

func office(t *testing.T, p *post, g *guests) *Office {
	t.Helper()
	b := brand.Default()
	b.Company = "Fernhill & Sons"
	o, err := New(Config{Face: face.Client, Origin: origin, From: "Portal@fernhill.example", Brand: b, Sender: p, Data: g, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	o.retry = time.Millisecond
	return o
}

func TestCode(t *testing.T) {
	p := &post{}
	o := office(t, p, &guests{})
	for _, c := range []Code{
		{"stranger@nowhere.example", "11111111", "en"},
		{"late@acme.example", "22222222", "en"},
		{"anna@acme.example", "01234567", "en"},
		{"anna@acme.example", "76543210", "ru"},
	} {
		o.code(t.Context(), c)
	}
	if len(p.sent) != 2 {
		t.Fatalf("%d letters", len(p.sent))
	}
	for i, want := range [][]string{{"Your sign-in code: Client portal", "0123 4567", "never ask"}, {"Код для входа: Портал клиента", "7654 3210", "никогда не просим"}} {
		m := p.sent[i]
		if m.To.Address != "anna@acme.example" || m.From.Address != "portal@fernhill.example" || m.From.Name != "Fernhill & Sons" || !m.Transactional {
			t.Errorf("the envelope: %+v", m)
		}
		if m.Subject != want[0] || !strings.Contains(m.Text, want[1]) || !strings.Contains(m.HTML, want[1]) || !strings.Contains(m.Text, want[2]) {
			t.Errorf("the letter: %s\n%s", m.Subject, m.Text)
		}
		if strings.Contains(strings.ReplaceAll(m.Subject, " ", ""), want[1][:4]) {
			t.Errorf("the code is in the subject, which a locked phone shows: %s", m.Subject)
		}
		if _, _, err := mail.Build(m); err != nil {
			t.Error(err)
		}
	}
}

// TestLinks: every address in a letter is the portal's plain one, so a
// forwarded letter or a mail scanner opens nothing.
func TestLinks(t *testing.T) {
	p, g := &post{}, &guests{letters: []store.Letter{{Membership: "SECRET-ID", Email: "anna@acme.example", Organization: projection.OrganizationRecord{Name: "GUEST-TYPED", Language: "ru", ContactName: "Vera <b>", ContactEmail: "vera@fernhill.example"}}}}
	o := office(t, p, g)
	o.code(t.Context(), Code{"anna@acme.example", "01234567", "en"})
	o.invite(t.Context())
	if len(p.sent) != 2 || len(g.noted) != 1 {
		t.Fatalf("%d letters, noted %v", len(p.sent), g.noted)
	}
	for _, m := range p.sent {
		for _, body := range []string{m.Text, m.HTML} {
			for _, part := range strings.Split(body, "http")[1:] {
				link := "http" + strings.FieldsFunc(part, func(r rune) bool { return strings.ContainsRune(" \n\"<", r) })[0]
				if link != origin {
					t.Errorf("a letter has the link %s", link)
				}
			}
			for _, bad := range []string{"SECRET-ID", "GUEST-TYPED", "<b>"} {
				if strings.Contains(m.HTML, bad) {
					t.Errorf("a letter has %q:\n%s", bad, body)
				}
			}
		}
	}
	if m := p.sent[1]; m.ReplyTo != "vera@fernhill.example" || m.Subject != "Приглашение: Портал клиента" || !strings.Contains(m.Text, "anna@acme.example") {
		t.Errorf("the invitation: %+v", m)
	}
}

func TestInvitationWords(t *testing.T) {
	for _, c := range []struct {
		lang, contact, company, want string
	}{
		{"en", "Vera", "Fernhill", "Vera from Fernhill invites you to Portal."},
		{"en", "Vera", "", "Vera invites you to Portal."},
		{"en", "", "Fernhill", "Fernhill invites you to Portal."},
		{"en", "", "", "You are invited to Portal."},
		{"ru", "Вера", "Fernhill", "Приглашение отправил сотрудник компании Fernhill: Вера. Вас приглашают в «Portal»."},
		{"ru", "Вера", "", "Приглашение отправил сотрудник Вера. Вас приглашают в «Portal»."},
		{"ru", "", "Fernhill", "Компания Fernhill приглашает вас в «Portal»."},
		{"ru", "", "", "Вас приглашают в «Portal»."},
	} {
		got := invitationText(c.lang, invitation{portal: "Portal", company: c.company, contact: c.contact, email: "a@b.example", origin: origin})
		if got.paragraphs[1] != c.want {
			t.Errorf("%q, want %q", got.paragraphs[1], c.want)
		}
	}
}

// TestFailures: a code is tried a few times, unless the server refuses it
// for good; a failed invitation is not noted as sent.
func TestFailures(t *testing.T) {
	down := errors.New("connection refused")
	for _, c := range []struct {
		name  string
		post  *post
		calls int
		sent  int
	}{
		{"a hiccup", &post{fail: 2, err: down}, 3, 1},
		{"a server that is down", &post{fail: 9, err: down}, codeTries, 0},
		{"an address that does not exist", &post{fail: 9, err: &mail.SMTPError{Code: 550}}, 1, 0},
	} {
		o := office(t, c.post, &guests{})
		o.code(t.Context(), Code{"anna@acme.example", "01234567", "en"})
		if c.post.calls != c.calls || len(c.post.sent) != c.sent {
			t.Errorf("%s: %d calls, %d letters", c.name, c.post.calls, len(c.post.sent))
		}
	}
	g := &guests{letters: []store.Letter{{Membership: "m", Email: "anna@acme.example"}}}
	office(t, &post{fail: 1, err: down}, g).invite(t.Context())
	if len(g.noted) != 0 {
		t.Error("an invitation that did not go was noted as sent")
	}
}

// TestQueue: a full queue drops a code and does not make a visitor wait.
func TestQueue(t *testing.T) {
	p := &post{}
	o := office(t, p, &guests{letters: []store.Letter{{Membership: "m", Email: "anna@acme.example"}}})
	for range waiting + 5 {
		o.SendCode(Code{"stranger@nowhere.example", "01234567", "en"})
	}
	if len(o.codes) != waiting {
		t.Errorf("%d codes wait", len(o.codes))
	}
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { o.Run(ctx); close(ended) }()
	stop()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the office did not close")
	}
	if _, err := New(Config{From: "nobody"}); err == nil {
		t.Error("an office without an address")
	}
}
