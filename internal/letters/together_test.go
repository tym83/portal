package letters

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/mail"

	"github.com/tym83/portal/internal/store"
)

// relay is a mail server that takes its time over a letter: the one for an
// address, or its usual one. It notes when each letter came.
type relay struct {
	usual time.Duration
	slow  map[string]time.Duration

	mu   sync.Mutex
	open int
	most int
	came map[string]time.Time // by the subject and the address
}

func (r *relay) Send(ctx context.Context, m mail.Message) (string, error) {
	r.mu.Lock()
	r.open++
	r.most = max(r.most, r.open)
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.open--
	}()
	wait, ok := r.slow[m.To.Address]
	if !ok {
		wait = r.usual
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(wait):
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.came == nil {
		r.came = map[string]time.Time{}
	}
	r.came[m.Subject+" "+m.To.Address] = time.Now()
	return "<id>", nil
}

func (r *relay) at(letter string) time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.came[letter]
}

// everybody is a portal where every address but the strangers' is a guest's.
type everybody struct{ guests }

func (*everybody) MayEnter(_ context.Context, email string) (bool, error) {
	return !strings.HasSuffix(email, "@nowhere.example"), nil
}

// wait runs an office over the codes, in time that passes by itself, and
// tells how long the last one took to come.
func wait(t *testing.T, r *relay, codes ...Code) time.Duration {
	t.Helper()
	var took time.Duration
	synctest.Test(t, func(t *testing.T) {
		o := office(t, &post{}, &guests{})
		o.Sender, o.Data = r, &everybody{}
		start, last := time.Now(), codes[len(codes)-1]
		for _, c := range codes {
			o.SendCode(c)
		}
		ctx, stop := context.WithCancel(t.Context())
		ended := make(chan struct{})
		go func() { o.Run(ctx); close(ended) }()
		<-time.After(5 * time.Minute)
		stop()
		<-ended
		at := r.at("Код для входа: Портал клиента " + last.Email)
		if at.IsZero() {
			t.Fatal("the letter did not come")
		}
		took = at.Sub(start)
	})
	return took
}

func times(n int, c Code) []Code {
	out := make([]Code, n)
	for i := range out {
		out[i] = c
	}
	return out
}

// TestWaitTellsNothing: somebody with an access of their own asks for codes
// to another address and then for one of theirs. How long theirs takes is
// the same whether or not the other address is a guest's.
func TestWaitTellsNothing(t *testing.T) {
	own := Code{"mallory@acme.example", "22222222", "ru"}
	for _, usual := range []time.Duration{time.Millisecond, 150 * time.Millisecond, 900 * time.Millisecond, 4 * time.Second} {
		for _, probes := range []int{1, 7, 8, 12, 30, 100} {
			stranger := wait(t, &relay{usual: usual}, append(times(probes, Code{"stranger@nowhere.example", "11111111", "en"}), own)...)
			guest := wait(t, &relay{usual: usual}, append(times(probes, Code{"anna@acme.example", "11111111", "en"}), own)...)
			if stranger != guest {
				t.Errorf("a letter takes %v, %d probes: %v behind a stranger, %v behind a guest", usual, probes, stranger, guest)
			}
		}
	}
}

// TestSlowLetter: a letter the mail server is stuck on keeps no other
// waiting, and neither does an invitation.
func TestSlowLetter(t *testing.T) {
	r := &relay{usual: 100 * time.Millisecond, slow: map[string]time.Duration{"stuck@acme.example": time.Hour}}
	if took := wait(t, r, Code{"stuck@acme.example", "11111111", "en"}, Code{"anna@acme.example", "22222222", "ru"}); took != 100*time.Millisecond {
		t.Errorf("behind a stuck letter Anna waits for %v", took)
	}
	synctest.Test(t, func(t *testing.T) {
		r := &relay{slow: map[string]time.Duration{"stuck@acme.example": time.Hour}}
		g := &guests{letters: []store.Letter{{Membership: "m", Email: "stuck@acme.example"}}}
		o := office(t, &post{}, g)
		o.Sender = r
		ctx, stop := context.WithCancel(t.Context())
		ended := make(chan struct{})
		go func() { o.Run(ctx); close(ended) }()
		<-time.After(look + time.Second) // the invitation is on its way
		start := time.Now()
		o.SendCode(Code{"anna@acme.example", "22222222", "en"})
		<-time.After(time.Second)
		if at := r.at("Your sign-in code: Client portal anna@acme.example"); !at.Equal(start) {
			t.Errorf("behind an invitation the code came at %v, asked for at %v", at, start)
		}
		stop()
		<-ended
	})
}

// TestLettersAreBounded: a flood opens no more connections to the mail
// server than a server allows, and everything goes in the end.
func TestLettersAreBounded(t *testing.T) {
	r := &relay{usual: 20 * time.Second}
	wait(t, r, append(times(400, Code{"anna@acme.example", "11111111", "en"}), Code{"boris@acme.example", "22222222", "ru"})...)
	if r.most != underWay {
		t.Errorf("%d letters at once, the bound is %d", r.most, underWay)
	}
}

// TestLogHasNoAnswer: the mail server's own words may repeat the address,
// so the log has the code alone.
func TestLogHasNoAnswer(t *testing.T) {
	for _, err := range []error{
		&mail.SMTPError{Code: 550, Msg: "5.1.1 <anna@acme.example>: unknown"},
		&mail.SMTPError{Code: 451, Msg: "try later, anna@acme.example"},
		errors.New("short response: anna@acme.example"),
	} {
		var log bytes.Buffer
		p := &post{fail: 99, err: err}
		o := office(t, p, &guests{letters: []store.Letter{{Membership: "m-1", Email: "anna@acme.example"}}})
		o.Log = slog.New(slog.NewTextHandler(&log, nil))
		o.code(t.Context(), Code{"anna@acme.example", "01234567", "en"})
		o.invite(t.Context())
		var answer *mail.SMTPError
		if errors.As(err, &answer) && strings.Count(log.String(), "answered "+map[int]string{550: "550", 451: "451"}[answer.Code]) != 2 {
			t.Errorf("the log does not say the code: %s", log.String())
		}
		if strings.Contains(log.String(), "anna") || !strings.Contains(log.String(), "m-1") {
			t.Errorf("the log: %s", log.String())
		}
	}
}
