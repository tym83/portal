package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/projection"
)

// crm plays the owner application: it knows what the portal should hold and
// delivers the whole difference.
type crm struct {
	t       *testing.T
	s       *Store
	mark    int
	records map[string]Record
}

func newCRM(t *testing.T, s *Store) *crm {
	t.Helper()
	s.exec(t, `DELETE FROM reconciliations`)
	s.completed.Store(nil)
	return &crm{t: t, s: s, records: map[string]Record{}}
}

func record(t *testing.T, k projection.Kind, key, organization string, version int64, body any) Record {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return Record{Kind: k, Key: key, Organization: organization, Version: version, Hash: projection.Hash(raw), Body: raw}
}

func (c *crm) organization(key string) Record {
	return record(c.t, projection.Organization, key, key, 0, projection.OrganizationRecord{
		Name: strings.ToUpper(key), Phase: "sale", Language: "en", ContactName: "Vera", ContactTitle: "Manager", ContactEmail: "vera@seller.example",
	})
}

func (c *crm) member(id, organization, email string, version int64, until time.Time) Record {
	return record(c.t, projection.Member, id, organization, version, projection.MemberRecord{
		Name: "Guest " + id, Email: email, Role: "member", ExpiresAt: until.UTC().Format(time.RFC3339), State: projection.Invited,
	})
}

func expectOf(records map[string]Record) map[projection.Kind]string {
	out := map[projection.Kind]string{}
	for _, k := range delivered {
		var own []Record
		for _, r := range records {
			if r.Kind == k {
				own = append(own, r)
			}
		}
		slices.SortFunc(own, func(a, b Record) int { return strings.Compare(a.Key, b.Key) })
		var d projection.Digest
		for _, r := range own {
			d.Add(r.Key, r.Version, r.Hash)
		}
		out[k] = d.Sum()
	}
	return out
}

// delivery is what turns the portal into want.
func (c *crm) delivery(want ...Record) Delivery {
	next := map[string]Record{}
	for _, r := range want {
		next[string(r.Kind)+r.Key] = r
	}
	d := Delivery{Base: c.name(c.mark), Mark: c.name(c.mark + 1), Revision: int64(c.mark + 1), Expect: expectOf(next), Put: want}
	for k, r := range c.records {
		if _, stays := next[k]; !stays {
			d.Remove = append(d.Remove, Removal{r.Kind, r.Key, r.Version})
		}
	}
	return d
}

func (c *crm) name(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("mark-%d", n)
}

func (c *crm) deliver(want ...Record) {
	c.t.Helper()
	if refused, err := c.s.Reconcile(c.t.Context(), projection.CRM, c.delivery(want...)); err != nil || len(refused) != 0 {
		c.t.Fatal(refused, err)
	}
	c.mark++
	c.records = map[string]Record{}
	for _, r := range want {
		c.records[string(r.Kind)+r.Key] = r
	}
}

const (
	annaMail  = "anna@acme.example"
	borisMail = "boris@bridgewell.example"
)

// twoGuests is a portal with two organizations and a guest in each.
func twoGuests(t *testing.T) (*Store, *crm) {
	t.Helper()
	s := opened(t, t.TempDir())
	c := newCRM(t, s)
	c.deliver(c.organization("acme"), c.organization("bridgewell"),
		c.member("m-anna", "acme", annaMail, 1, t0.Add(24*time.Hour)), c.member("m-boris", "bridgewell", borisMail, 1, t0.Add(24*time.Hour)))
	return s, c
}

func browser(name string) Browser { return Browser{Secret: name, Network: "192.0.2.1"} }

func (s *Store) enterAs(t *testing.T, name, email string) string {
	t.Helper()
	code, err := s.NewCode(t.Context(), browser(name), email)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := s.SignIn(t.Context(), browser(name), code, "")
	if err != nil {
		t.Fatal(err)
	}
	return secret
}

func (s *Store) sees(t *testing.T, secret, organization string) error {
	t.Helper()
	g, err := s.Session(t.Context(), secret)
	if err != nil {
		return err
	}
	p, err := s.Space(t.Context(), g, organization)
	if err != nil {
		return err
	}
	_, err = p.Profile(t.Context())
	return err
}

func TestSignIn(t *testing.T) {
	s, _ := twoGuests(t)
	secret := s.enterAs(t, "phone", annaMail)
	g, err := s.Session(t.Context(), secret)
	if err != nil || g.Email != annaMail {
		t.Fatalf("session %+v, %v", g, err)
	}
	spaces, err := s.Spaces(t.Context(), g)
	if err != nil || len(spaces) != 1 || spaces[0].Organization() != "acme" {
		t.Fatalf("spaces %v, %v", spaces, err)
	}
	x, err := spaces[0].Profile(t.Context())
	if err != nil || x.Organization.Name != "ACME" || x.Organization.ContactName != "Vera" || x.Member.Name != "Guest m-anna" {
		t.Errorf("profile %+v, %v", x, err)
	}
	for _, organization := range []string{"bridgewell", "nobody", ""} {
		if err := s.sees(t, secret, organization); !errors.Is(err, ErrNotFound) {
			t.Errorf("Anna enters %q: %v", organization, err)
		}
	}
	joined, err := s.Members(t.Context())
	if err != nil || len(joined) != 2 || !joined[0].JoinedAt.Equal(t0) || !joined[1].JoinedAt.IsZero() {
		t.Errorf("the first sign-ins are reported as %+v, %v", joined, err)
	}
	if err := s.SignOut(t.Context(), secret); err != nil {
		t.Fatal(err)
	}
	if err := s.sees(t, secret, "acme"); !errors.Is(err, ErrNotFound) {
		t.Errorf("after the sign-out: %v", err)
	}
}

// TestCode: a code works once, for ten minutes, five tries and one browser.
func TestCode(t *testing.T) {
	wrong := func(code string) string {
		if code[0] == '0' {
			return "1" + code[1:]
		}
		return "0" + code[1:]
	}
	for _, c := range []struct {
		name string
		use  func(t *testing.T, s *Store, code string) error
		want error
	}{
		{"the right code", func(t *testing.T, s *Store, code string) error {
			t.Helper()
			_, err := s.SignIn(t.Context(), browser("phone"), code, "")
			return err
		}, nil},
		{"a wrong code", func(t *testing.T, s *Store, code string) error {
			t.Helper()
			_, err := s.SignIn(t.Context(), browser("phone"), wrong(code), "")
			return err
		}, ErrWrongCode},
		{"the fifth try", func(t *testing.T, s *Store, code string) error {
			t.Helper()
			for range 4 {
				_, _ = s.SignIn(t.Context(), browser("phone"), wrong(code), "")
			}
			_, err := s.SignIn(t.Context(), browser("phone"), code, "")
			return err
		}, nil},
		{"the sixth try", func(t *testing.T, s *Store, code string) error {
			t.Helper()
			for range 5 {
				_, _ = s.SignIn(t.Context(), browser("phone"), wrong(code), "")
			}
			_, err := s.SignIn(t.Context(), browser("phone"), code, "")
			return err
		}, ErrNoCode},
		{"a second time", func(t *testing.T, s *Store, code string) error {
			t.Helper()
			if _, err := s.SignIn(t.Context(), browser("phone"), code, ""); err != nil {
				t.Fatal(err)
			}
			_, err := s.SignIn(t.Context(), browser("phone"), code, "")
			return err
		}, ErrNoCode},
		{"another browser", func(t *testing.T, s *Store, code string) error {
			t.Helper()
			_, err := s.SignIn(t.Context(), browser("thief"), code, "")
			return err
		}, ErrNoCode},
		{"another browser with a code of its own", func(t *testing.T, s *Store, code string) error {
			t.Helper()
			if _, err := s.NewCode(t.Context(), browser("thief"), annaMail); err != nil {
				t.Fatal(err)
			}
			_, err := s.SignIn(t.Context(), browser("thief"), code, "")
			return err
		}, ErrWrongCode},
		{"after ten minutes", func(t *testing.T, s *Store, code string) error {
			t.Helper()
			s.now = func() time.Time { return t0.Add(CodeLife) }
			_, err := s.SignIn(t.Context(), browser("phone"), code, "")
			return err
		}, ErrNoCode},
		{"after a newer code", func(t *testing.T, s *Store, code string) error {
			t.Helper()
			if _, err := s.NewCode(t.Context(), browser("phone"), annaMail); err != nil {
				t.Fatal(err)
			}
			_, err := s.SignIn(t.Context(), browser("phone"), code, "")
			return err
		}, ErrWrongCode},
		{"after the access was closed", func(t *testing.T, s *Store, code string) error {
			t.Helper()
			if err := s.Revoke(t.Context(), Revocation{"m-anna", 1}); err != nil {
				t.Fatal(err)
			}
			_, err := s.SignIn(t.Context(), browser("phone"), code, "")
			return err
		}, ErrWrongCode},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _ := twoGuests(t)
			code, err := s.NewCode(t.Context(), browser("phone"), annaMail)
			if err != nil || len(code) != CodeDigits {
				t.Fatalf("code %q, %v", code, err)
			}
			if err := c.use(t, s, code); !errors.Is(err, c.want) {
				t.Errorf("%v, want %v", err, c.want)
			}
		})
	}
}

// TestTriesAtOnce: many tries at the same moment are still five.
func TestTriesAtOnce(t *testing.T) {
	s, _ := twoGuests(t)
	if _, err := s.NewCode(t.Context(), browser("phone"), annaMail); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	compared := 0
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			_, err := s.SignIn(t.Context(), browser("phone"), "x", "")
			mu.Lock()
			defer mu.Unlock()
			if errors.Is(err, ErrWrongCode) {
				compared++
			} else if !errors.Is(err, ErrNoCode) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if compared != CodeTries {
		t.Errorf("%d codes were compared", compared)
	}
}

// TestUninvited: an address nobody invited gets a code in the same way, and
// the right code opens nothing.
func TestUninvited(t *testing.T) {
	s, _ := twoGuests(t)
	const stranger = "stranger@nowhere.example"
	code, err := s.NewCode(t.Context(), browser("phone"), stranger)
	if err != nil || len(code) != CodeDigits {
		t.Fatalf("code %q, %v", code, err)
	}
	if _, err := s.SignIn(t.Context(), browser("phone"), code, ""); !errors.Is(err, ErrWrongCode) {
		t.Errorf("the right code of a stranger: %v", err)
	}
	for email, want := range map[string]bool{annaMail: true, stranger: false, "": false} {
		if got, err := s.MayEnter(t.Context(), email); err != nil || got != want {
			t.Errorf("%s may enter: %v, %v", email, got, err)
		}
	}
}

// TestCodeIsSealed: the file has neither the code nor the cookies.
func TestCodeIsSealed(t *testing.T) {
	dir := t.TempDir()
	s := opened(t, dir)
	c := newCRM(t, s)
	c.deliver(c.organization("acme"), c.member("m", "acme", annaMail, 1, t0.Add(time.Hour)))
	code, err := s.NewCode(t.Context(), browser("BROWSER-SECRET"), annaMail)
	if err != nil {
		t.Fatal(err)
	}
	secret := s.enterAs(t, "OTHER-SECRET", annaMail)
	for _, mark := range []string{code, "BROWSER-SECRET", "OTHER-SECRET", secret} {
		if holds(t, dir, mark) {
			t.Errorf("a file has %q", mark)
		}
	}
	// A code dies with the process, whose key sealed it.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = opened(t, dir)
	if _, err := s.SignIn(t.Context(), browser("BROWSER-SECRET"), code, ""); !errors.Is(err, ErrNoCode) {
		t.Errorf("a code after a restart: %v", err)
	}
}

// TestMovedCode: a code that somebody moved to their own browser in the
// file, or to another address, is worth nothing there.
func TestMovedCode(t *testing.T) {
	for name, move := range map[string]string{
		"browser": `UPDATE challenges SET browser = '` + browser("thief").id() + `'`,
		"address": `UPDATE challenges SET email = '` + borisMail + `', browser = '` + browser("thief").id() + `'`,
	} {
		s, _ := twoGuests(t)
		code, err := s.NewCode(t.Context(), browser("phone"), annaMail)
		if err != nil {
			t.Fatal(err)
		}
		s.exec(t, move)
		if _, err := s.SignIn(t.Context(), browser("thief"), code, ""); !errors.Is(err, ErrWrongCode) {
			t.Errorf("moved to another %s: %v", name, err)
		}
	}
}

// TestSessions: a new sign-in ends the old session of the browser and
// leaves the other browsers; a session ends after fourteen days.
func TestSessions(t *testing.T) {
	s, c := twoGuests(t)
	phone, laptop := s.enterAs(t, "phone", annaMail), s.enterAs(t, "laptop", annaMail)
	code, err := s.NewCode(t.Context(), browser("phone"), annaMail)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.SignIn(t.Context(), browser("phone"), code, phone)
	if err != nil || again == phone {
		t.Fatalf("the sign-in kept the session: %v", err)
	}
	if err := s.sees(t, phone, "acme"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the old session works: %v", err)
	}
	for _, x := range []string{again, laptop} {
		if err := s.sees(t, x, "acme"); err != nil {
			t.Error(err)
		}
	}
	later := t0.Add(face.SessionLife)
	s.now = func() time.Time { return later }
	c.deliver(c.organization("acme"), c.member("m-anna", "acme", annaMail, 2, later.Add(time.Hour)))
	if err := s.sees(t, laptop, "acme"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a session of fourteen days: %v", err)
	}
}

// TestStrangersCannotLockOut: requests for a guest's address from other
// browsers use up the strangers' limit, not the guest's.
func TestStrangersCannotLockOut(t *testing.T) {
	s, _ := twoGuests(t)
	s.enterAs(t, "phone", annaMail)
	refused := 0
	for i := range 100 {
		b := Browser{Secret: fmt.Sprint("bot-", i), Network: fmt.Sprintf("198.51.100.%d", i)}
		_, err := s.NewCode(t.Context(), b, annaMail)
		if often, ok := errors.AsType[*TooOftenError](err); ok {
			if often.Wait <= 0 {
				t.Fatal("a refusal without a time")
			}
			refused++
		} else if err != nil {
			t.Fatal(err)
		}
	}
	// Sixty letters an hour for a mailbox, and Anna's first code was one of
	// them: her browser was a stranger then.
	if refused != 100-59 {
		t.Errorf("%d of a hundred bots were refused", refused)
	}
	s.enterAs(t, "phone", annaMail) // her own browser still gets a code

	// The three codes of a pair, and the limit of a network.
	for i := range 4 {
		_, err := s.NewCode(t.Context(), browser("one"), borisMail)
		var often *TooOftenError
		if errors.As(err, &often) != (i == 3) {
			t.Errorf("request %d of a pair: %v", i+1, err)
		}
	}
	got := 0
	for i := range 60 {
		if _, err := s.NewCode(t.Context(), Browser{Secret: fmt.Sprint("n", i), Network: "2001:db8::/64"}, fmt.Sprintf("a%d@x.example", i)); err == nil {
			got++
		}
	}
	if got != 30 {
		t.Errorf("a network got %d codes", got)
	}
	s.now = func() time.Time { return t0.Add(5 * time.Minute) }
	if _, err := s.NewCode(t.Context(), browser("one"), borisMail); err != nil {
		t.Errorf("a third of the time later: %v", err)
	}
}

// TestNewGuestIsNotLockedOut: a guest who has never signed in gets their
// first code while somebody else asks for codes to the same address all day.
func TestNewGuestIsNotLockedOut(t *testing.T) {
	s, c := twoGuests(t)
	now := t0
	s.now = func() time.Time { return now }
	for hour := range 5 {
		c.deliver(c.organization("acme"), c.member("m-anna", "acme", annaMail, 1, t0.Add(24*time.Hour)))
		sent := 0
		for i := range 40 {
			b := Browser{Secret: fmt.Sprintf("bot-%d-%d", hour, i), Network: "203.0.113.9"}
			if _, err := s.NewCode(t.Context(), b, annaMail); err == nil {
				sent++
			}
		}
		if sent > 12 {
			t.Errorf("hour %d: one network sent %d letters to a mailbox", hour, sent)
		}
		b := Browser{Secret: fmt.Sprint("annas-new-phone-", hour), Network: "192.0.2.55"}
		code, err := s.NewCode(t.Context(), b, annaMail)
		if err != nil {
			t.Fatalf("hour %d: Anna gets no code: %v", hour, err)
		}
		if _, err := s.SignIn(t.Context(), b, code, ""); err != nil {
			t.Fatalf("hour %d: Anna does not get in: %v", hour, err)
		}
		now = now.Add(time.Hour)
	}
}

// TestMailboxCap: many networks together send a mailbox sixty letters an
// hour. When that is reached, the code a guest got before still opens the
// portal from the browser that asked for it, also after another request.
func TestMailboxCap(t *testing.T) {
	s, _ := twoGuests(t)
	phone := Browser{Secret: "annas-first-phone", Network: "192.0.2.55"}
	code, err := s.NewCode(t.Context(), phone, annaMail)
	if err != nil {
		t.Fatal(err)
	}
	sent := 1
	for network := range 30 {
		for i := range 12 {
			b := Browser{Secret: fmt.Sprintf("bot-%d-%d", network, i), Network: fmt.Sprintf("198.51.100.%d", network)}
			if _, err := s.NewCode(t.Context(), b, annaMail); err == nil {
				sent++
			}
		}
	}
	if sent != 60 {
		t.Errorf("%d letters in an hour", sent)
	}
	for _, b := range []Browser{phone, {Secret: "another-phone", Network: "192.0.2.56"}} {
		if _, err := s.NewCode(t.Context(), b, annaMail); err == nil {
			t.Error("the cap does not hold")
		} else if often, ok := errors.AsType[*TooOftenError](err); !ok || often.Wait > 2*time.Minute {
			t.Errorf("after the cap: %v", err)
		}
	}
	if _, err := s.SignIn(t.Context(), phone, code, ""); err != nil {
		t.Errorf("the code from before the cap: %v", err)
	}
	// Other mailboxes are not affected.
	if _, err := s.NewCode(t.Context(), browser("one"), borisMail); err != nil {
		t.Errorf("another guest: %v", err)
	}
}

// TestNetworkKeepsTries: others in the guest's network can make them wait,
// but do not use up the tries of their code.
func TestNetworkKeepsTries(t *testing.T) {
	s, _ := twoGuests(t)
	now := t0
	s.now = func() time.Time { return now }
	code, err := s.NewCode(t.Context(), browser("phone"), annaMail)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		b := browser(fmt.Sprint("neighbour-", i))
		if _, err := s.NewCode(t.Context(), b, fmt.Sprintf("n%d@x.example", i)); err != nil {
			t.Fatal(err)
		}
		for range CodeTries {
			if _, err := s.SignIn(t.Context(), b, "x", ""); !errors.Is(err, ErrWrongCode) {
				t.Fatal(err)
			}
		}
	}
	for range 2 * CodeTries {
		if _, err := s.SignIn(t.Context(), browser("phone"), code, ""); !isTooOften(err) {
			t.Fatalf("the network's limit: %v", err)
		}
	}
	now = now.Add(time.Minute)
	if _, err := s.SignIn(t.Context(), browser("phone"), code, ""); err != nil {
		t.Errorf("a minute later: %v", err)
	}
}

func isTooOften(err error) bool {
	_, ok := errors.AsType[*TooOftenError](err)
	return ok
}

// TestCountersAreCapped: a flood of new keys does not grow the file without
// end, and it does not free the key that was used up.
func TestCountersAreCapped(t *testing.T) {
	s, _ := twoGuests(t)
	for range 3 {
		if _, err := s.NewCode(t.Context(), browser("one"), borisMail); err != nil {
			t.Fatal(err)
		}
	}
	s.exec(t, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?) INSERT INTO rate_counters SELECT 'code-network', 'flood' || i, 0.9, 0 FROM n`, maxCounters+500)
	if _, err := s.NewCode(t.Context(), browser("two"), "new@x.example"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRowContext(t.Context(), `SELECT count(*) FROM rate_counters`).Scan(&n); err != nil || n != maxCounters {
		t.Errorf("%d counters, %v", n, err)
	}
	var often *TooOftenError
	if _, err := s.NewCode(t.Context(), browser("one"), borisMail); !errors.As(err, &often) {
		t.Errorf("the flood freed a used up counter: %v", err)
	}
}

// TestOutOfDate: without a fresh reconciliation nobody is let in, signed in
// or not, and nothing is sent.
func TestOutOfDate(t *testing.T) {
	s, c := twoGuests(t)
	secret := s.enterAs(t, "phone", annaMail)
	code, err := s.NewCode(t.Context(), browser("laptop"), annaMail)
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.Session(t.Context(), secret)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Space(t.Context(), g, "acme")
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return t0.Add(FreshFor) }
	if err := s.sees(t, secret, "acme"); err != nil {
		t.Errorf("at fifteen minutes: %v", err)
	}
	s.now = func() time.Time { return t0.Add(FreshFor + time.Second) }
	for name, err := range map[string]error{
		"a session": s.sees(t, secret, "acme"),
		"an open space": func() error {
			_, err := p.Profile(t.Context())
			return err
		}(),
		"an address": func() error {
			_, err := s.MayEnter(t.Context(), annaMail)
			return err
		}(),
		"an invitation": func() error {
			_, err := s.Invitation(t.Context())
			return err
		}(),
	} {
		if !errors.Is(err, ErrOutOfDate) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.SignIn(t.Context(), browser("laptop"), code, ""); err != nil && !errors.Is(err, ErrNoCode) {
		t.Errorf("a code: %v", err)
	}
	c.deliver(c.organization("acme"), c.member("m-anna", "acme", annaMail, 1, t0.Add(24*time.Hour)))
	if err := s.sees(t, secret, "acme"); err != nil {
		t.Errorf("after a reconciliation: %v", err)
	}
}

// TestRestart: after a start nobody is let in before the CRM has compared
// the list of guests again, however fresh the stored time looks. Then a
// session goes on, unless the data is old: a restored copy brings none back.
func TestRestart(t *testing.T) {
	for name, c := range map[string]struct {
		stored time.Duration // from now, of the last reconciliation in the file
		want   error
	}{
		"a restart":                 {0, nil},
		"an old copy":               {-time.Hour, ErrNotFound},
		"a clock that was set back": {time.Hour, ErrNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			dir, now := t.TempDir(), time.Now()
			s, err := Open(t.Context(), dir, face.Client)
			if err != nil {
				t.Fatal(err)
			}
			x := newCRM(t, s)
			list := []Record{x.organization("acme"), x.member("m", "acme", annaMail, 1, now.Add(24*time.Hour))}
			x.deliver(list...)
			secret := s.enterAs(t, "phone", annaMail)
			s.exec(t, `UPDATE reconciliations SET completed_at = ?`, now.Add(c.stored).Unix())
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if s, err = Open(t.Context(), dir, face.Client); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() })
			if err := s.sees(t, secret, "acme"); !errors.Is(err, ErrOutOfDate) {
				t.Errorf("before the first reconciliation: %v", err)
			}
			x.s = s
			x.deliver(list...)
			if err := s.sees(t, secret, "acme"); !errors.Is(err, c.want) {
				t.Errorf("after it: %v, want %v", err, c.want)
			}
		})
	}
}
