// Package letters writes and sends the portal's mail: sign-in codes and
// invitations. It runs away from the guests' requests, so how long a letter
// takes, and whether there is one at all, does not show in an answer.
//
// A letter holds nothing a guest typed and no secret link: it names the
// portal's ordinary address, and whoever opens it still has to sign in.
package letters

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	nmail "net/mail"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/brand"
	"github.com/aenix-io/aemarket/pkg/platform/mail"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/store"
)

// Sender hands a letter to the mail server.
type Sender interface {
	Send(ctx context.Context, m mail.Message) (string, error)
}

// Data is what the letters need to know.
type Data interface {
	// MayEnter reports whether an address has an open membership.
	MayEnter(ctx context.Context, email string) (bool, error)
	Invitation(ctx context.Context) (store.Letter, error)
	Sent(ctx context.Context, membership string) error
}

// Config is what the letters are written with.
type Config struct {
	Face face.Face
	// Origin is the portal's address, From the one letters come from.
	Origin string
	From   string
	Brand  *brand.Brand
	Sender Sender
	Data   Data
	Log    *slog.Logger
}

// Code is a code to send to an address that may be a guest's.
type Code struct {
	Email, Code, Lang string
}

const (
	// waiting is how many codes may wait. More at once is an attack, and
	// whoever is left out asks again.
	waiting = 1000
	// look is how often invitations are looked for.
	look = 5 * time.Second
	// sendTime bounds one letter, codeTries how often a code is tried.
	sendTime  = 30 * time.Second
	codeTries = 3
	// starts is how many codes are taken up in a turn. A code holds its
	// place for a whole turn, however soon it is done: one that nobody waits
	// for takes no time, and the place it freed early would tell everybody
	// behind it that the address is not a guest's.
	starts = 8
	turn   = time.Second
	// underWay bounds the letters that a slow mail server keeps open. It is
	// reached only when a letter takes more than six seconds.
	underWay = 48
)

// Office sends the letters.
type Office struct {
	Config
	codes  chan Code
	domain string
	retry  time.Duration
}

// New makes the office; Run sends.
func New(c Config) (*Office, error) {
	from, ok := mail.Normalize(c.From)
	if !ok {
		return nil, errors.New("the address letters come from is not a mail address")
	}
	c.From = from
	_, domain, _ := strings.Cut(from, "@")
	return &Office{Config: c, codes: make(chan Code, waiting), domain: domain, retry: 2 * time.Second}, nil
}

// SendCode queues a code. It never waits and tells nothing about the
// address.
func (o *Office) SendCode(c Code) {
	select {
	case o.codes <- c:
	default:
		o.Log.Error("too many sign-in codes wait; one was dropped")
	}
}

// Run sends until the context ends, and returns when the last letter is
// done. Letters go side by side: a slow one keeps nobody else's waiting.
func (o *Office) Run(ctx context.Context) {
	var work sync.WaitGroup
	defer work.Wait()
	work.Go(func() { o.invitations(ctx) })
	places, open := make(chan struct{}, starts), make(chan struct{}, underWay)
	for take(ctx, places) && take(ctx, open) {
		select {
		case <-ctx.Done():
			return
		case c := <-o.codes:
			time.AfterFunc(turn, func() { <-places })
			work.Go(func() {
				defer func() { <-open }()
				o.code(ctx, c)
			})
		}
	}
}

// take waits for a place; false when the context ends first.
func take(ctx context.Context, places chan<- struct{}) bool {
	select {
	case <-ctx.Done():
		return false
	case places <- struct{}{}:
		return true
	}
}

func (o *Office) invitations(ctx context.Context) {
	tick := time.NewTicker(look)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			o.invite(ctx)
		}
	}
}

func (o *Office) code(ctx context.Context, c Code) {
	yes, err := o.Data.MayEnter(ctx, c.Email)
	if err != nil {
		o.Log.ErrorContext(ctx, "a sign-in code was not sent", "error", err)
		return
	}
	if !yes {
		return
	}
	m := o.letter(c.Email, codeText(c.Lang, c.Code, o.name(c.Lang), o.Origin))
	for try := 1; ; try++ {
		if err = o.send(ctx, m); err == nil || mail.Permanent(err) || try == codeTries {
			break
		}
		t := time.NewTimer(o.retry)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
	if err != nil {
		// Without the address and the server's words, which may repeat it:
		// the log names no guest.
		o.Log.ErrorContext(ctx, "a sign-in code was not sent", "reason", mail.Reason(err))
	}
}

// invite sends the invitations that wait, one after another.
func (o *Office) invite(ctx context.Context) {
	for ctx.Err() == nil {
		x, err := o.Data.Invitation(ctx)
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrOutOfDate) {
			return
		}
		if err != nil {
			o.Log.ErrorContext(ctx, "the invitations do not read", "error", err)
			return
		}
		lang := x.Organization.Language
		m := o.letter(x.Email, invitationText(lang, invitation{
			portal: o.name(lang), company: o.Brand.Company, contact: x.Organization.ContactName, email: x.Email, origin: o.Origin,
		}))
		m.ReplyTo = x.Organization.ContactEmail
		if err := o.send(ctx, m); err != nil {
			o.Log.ErrorContext(ctx, "an invitation was not sent; it is tried again", "membership", x.Membership, "reason", mail.Reason(err))
			continue
		}
		if err := o.Data.Sent(ctx, x.Membership); err != nil {
			o.Log.ErrorContext(ctx, "an invitation went, but this was not noted", "membership", x.Membership, "error", err)
			return
		}
	}
}

func (o *Office) send(ctx context.Context, m mail.Message) error {
	ctx, cancel := context.WithTimeout(ctx, sendTime)
	defer cancel()
	if _, err := o.Sender.Send(ctx, m); err != nil {
		return fmt.Errorf("mail server: %w", err)
	}
	return nil
}

func (o *Office) name(lang string) string {
	return o.Brand.Name(o.Face.App(), lang, o.Face.Neutral())
}

// text is a letter before it is made into a message.
type text struct {
	subject string
	// paragraphs are plain text; the one at big is shown large.
	paragraphs []string
	big        int
}

func (o *Office) letter(to string, t text) mail.Message {
	var b strings.Builder
	b.WriteString(`<div style="font:16px/1.5 Lato,Arial,sans-serif;max-width:32em">`)
	for i, p := range t.paragraphs {
		style := ""
		if i == t.big {
			style = ` style="font-size:28px;font-weight:700;letter-spacing:2px"`
		}
		s := html.EscapeString(p)
		if u, err := url.Parse(o.Origin); err == nil && u.Host != "" {
			s = strings.ReplaceAll(s, o.Origin, `<a href="`+html.EscapeString(o.Origin)+`">`+html.EscapeString(o.Origin)+`</a>`)
		}
		b.WriteString("<p" + style + ">" + s + "</p>")
	}
	b.WriteString("</div>")
	return mail.Message{
		From: nmail.Address{Name: o.Brand.MailSender(o.Face.Neutral().In("en")), Address: o.From}, To: nmail.Address{Address: to},
		Subject: t.subject, HTML: b.String(), Text: strings.Join(t.paragraphs, "\n\n") + "\n",
		MessageIDDomain: o.domain, Transactional: true, Headers: map[string]string{"X-Auto-Response-Suppress": "All"},
	}
}
