package store

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"strconv"
	"testing"
	"time"

	"github.com/tym83/portal/internal/projection"
)

// TestReconcileRefusals: a delivery that would break a rule leaves
// everything as it was, the mark included.
func TestReconcileRefusals(t *testing.T) {
	later := t0.Add(24 * time.Hour)
	for _, c := range []struct {
		name  string
		spoil func(c *crm, d *Delivery)
		want  error
	}{
		{"another base", func(_ *crm, d *Delivery) { d.Base = "mark-7" }, ErrOtherBase},
		{"something is missing", func(_ *crm, d *Delivery) { d.Put = d.Put[:len(d.Put)-1] }, ErrIncomplete},
		{"another hash", func(_ *crm, d *Delivery) { d.Put[0].Hash = projection.Hash(nil) }, ErrBadRecord},
		{"an unknown field", func(c *crm, d *Delivery) {
			d.Put = append(d.Put, record(c.t, projection.Organization, "x", "x", 0, map[string]string{"name": "X", "probability": "90"}))
		}, ErrBadRecord},
		{"a kind that is not delivered so", func(c *crm, d *Delivery) {
			d.Put = append(d.Put, record(c.t, projection.Document, "x", "acme", 0, map[string]string{}))
		}, ErrBadRecord},
		{"a member of nobody", func(c *crm, d *Delivery) { d.Put = append(d.Put, c.member("x", "nobody", "x@x.example", 1, later)) }, ErrBadRecord},
		{"another address for a membership", func(c *crm, d *Delivery) {
			d.Put = []Record{c.member("m-anna", "acme", "mallory@evil.example", 2, later)}
		}, ErrBadRecord},
		{"another organization for a membership", func(c *crm, d *Delivery) { d.Put = []Record{c.member("m-anna", "bridgewell", annaMail, 2, later)} }, ErrBadRecord},
		{"a lower version", func(c *crm, d *Delivery) { d.Put = []Record{c.member("m-boris", "bridgewell", borisMail, 1, later)} }, ErrBadRecord},
		{"an access that is closed", func(c *crm, d *Delivery) {
			d.Put = append(d.Put, c.member("m-closed", "acme", "c@acme.example", 3, later))
		}, ErrRevoked},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, x := twoGuests(t)
			boris := x.member("m-boris", "bridgewell", borisMail, 2, later)
			x.deliver(x.organization("acme"), x.organization("bridgewell"), x.member("m-anna", "acme", annaMail, 1, later), boris)
			if err := s.Revoke(t.Context(), Revocation{"m-closed", 3}); err != nil {
				t.Fatal(err)
			}
			before, err := s.Members(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			d := x.delivery(x.organization("acme"), x.organization("bridgewell"), x.member("m-anna", "acme", annaMail, 1, later), boris,
				x.member("m-new", "acme", "new@acme.example", 1, later))
			c.spoil(x, &d)
			if err := s.Reconcile(t.Context(), projection.CRM, d); !errors.Is(err, c.want) {
				t.Fatalf("%v, want %v", err, c.want)
			}
			after, err := s.Members(t.Context())
			if err != nil || fmt.Sprint(after) != fmt.Sprint(before) {
				t.Errorf("the members are %v, they were %v; %v", after, before, err)
			}
			if at, err := s.Standing(t.Context()); err != nil || at.Mark != "mark-2" {
				t.Errorf("the mark is %q, %v", at.Mark, err)
			}
		})
	}
}

// TestRevoke: closing stops an open session at its next read, leaves no
// trace of the person and is never undone by something older.
func TestRevoke(t *testing.T) {
	const mark = "mark-in-address@acme.example"
	dir := t.TempDir()
	s := opened(t, dir)
	c := newCRM(t, s)
	until := t0.Add(24 * time.Hour)
	organization, guest := c.organization("acme"), c.member("m", "acme", mark, 2, until)
	c.deliver(organization, guest)
	secret := s.enterAs(t, "phone", mark)
	if err := s.sees(t, secret, "acme"); err != nil {
		t.Fatal(err)
	}
	s.exec(t, `PRAGMA wal_checkpoint(TRUNCATE)`)
	if !holds(t, dir, mark) {
		t.Fatal("the test does not see the address before the closing")
	}
	// The call may come with an older version than the portal has.
	if err := s.Revoke(t.Context(), Revocation{"m", 1}); err != nil {
		t.Fatal(err)
	}
	if err := s.sees(t, secret, "acme"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the open session reads on: %v", err)
	}
	if holds(t, dir, mark) {
		t.Error("the address of the closed access is still in a file")
	}
	for _, version := range []int64{1, 2} {
		d := c.delivery(organization, c.member("m", "acme", mark, version, until))
		if err := s.Reconcile(t.Context(), projection.CRM, d); !errors.Is(err, ErrRevoked) {
			t.Errorf("version %d opens the closed access: %v", version, err)
		}
	}
	if err := s.Revoke(t.Context(), Revocation{"m", 1}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Revocations(t.Context()); err != nil || len(got) != 1 || got[0] != (Revocation{"m", 2}) {
		t.Errorf("revocations %v, %v", got, err)
	}
	if err := s.Revoke(t.Context(), Revocation{}); !errors.Is(err, ErrBadRecord) {
		t.Errorf("an empty revocation: %v", err)
	}
}

// TestTwoOrganizations: closing one membership of a person leaves the
// other, and the session with it.
func TestTwoOrganizations(t *testing.T) {
	s, c := twoGuests(t)
	until := t0.Add(24 * time.Hour)
	c.deliver(c.organization("acme"), c.organization("bridgewell"), c.member("m-anna", "acme", annaMail, 1, until), c.member("m-anna2", "bridgewell", annaMail, 1, until))
	secret := s.enterAs(t, "phone", annaMail)
	if err := s.Revoke(t.Context(), Revocation{"m-anna", 1}); err != nil {
		t.Fatal(err)
	}
	if err := s.sees(t, secret, "acme"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the closed organization: %v", err)
	}
	if err := s.sees(t, secret, "bridgewell"); err != nil {
		t.Errorf("the other organization: %v", err)
	}
}

func TestInvitations(t *testing.T) {
	s, c := twoGuests(t)
	first, err := s.Invitation(t.Context())
	if err != nil || first.Email == "" || first.Organization.ContactName != "Vera" {
		t.Fatalf("%+v, %v", first, err)
	}
	if err := s.Sent(t.Context(), first.Membership); err != nil {
		t.Fatal(err)
	}
	second, err := s.Invitation(t.Context())
	if err != nil || second.Membership == first.Membership {
		t.Fatalf("%+v, %v", second, err)
	}
	// The second one failed: it is tried again later, not at once.
	if x, err := s.Invitation(t.Context()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%+v, %v", x, err)
	}
	s.now = func() time.Time { return t0.Add(time.Minute) }
	if x, err := s.Invitation(t.Context()); err != nil || x.Membership != second.Membership {
		t.Fatalf("%+v, %v", x, err)
	}
	// Nobody is invited to what was closed before the letter went.
	if err := s.Revoke(t.Context(), Revocation{second.Membership, 1}); err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return t0.Add(10 * time.Minute) }
	if x, err := s.Invitation(t.Context()); !errors.Is(err, ErrNotFound) {
		t.Errorf("%+v, %v", x, err)
	}
	_ = c
}

func TestTidy(t *testing.T) {
	s, _ := twoGuests(t)
	s.enterAs(t, "phone", annaMail)
	if _, err := s.NewCode(t.Context(), browser("laptop"), "typo@nowhere.example"); err != nil {
		t.Fatal(err)
	}
	count := func() (n int) {
		t.Helper()
		if err := s.db.QueryRowContext(t.Context(), `SELECT (SELECT count(*) FROM challenges) + (SELECT count(*) FROM sessions) + (SELECT count(*) FROM rate_counters) + (SELECT count(*) FROM known_browsers)`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := s.Tidy(t.Context()); err != nil || count() == 0 {
		t.Fatalf("tidying removed what is in use: %v", err)
	}
	s.now = func() time.Time { return t0.Add(366 * 24 * time.Hour) }
	if err := s.Tidy(t.Context()); err != nil || count() != 0 {
		t.Errorf("%d rows are left, %v", count(), err)
	}
}

// TestInvariants plays random deliveries, closings, repeated and delayed
// messages, sign-ins and time, beside a plain model of what is right. A
// guest reads exactly while their membership is open, and the version that
// was closed never comes back.
func TestInvariants(t *testing.T) {
	t.Parallel()
	seeds := uint64(30)
	if testing.Short() {
		seeds = 5
	}
	for seed := range seeds {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			t.Parallel()
			playStore(t, rand.New(rand.NewPCG(seed, 11))) //nolint:gosec // a repeatable game, no secret
		})
	}
}

type model struct {
	version int64
	until   time.Time
}

func playStore(t *testing.T, rnd *rand.Rand) {
	t.Helper()
	s := opened(t, t.TempDir())
	c := newCRM(t, s)
	now := t0
	s.now = func() time.Time { return now }
	orgs := []Record{c.organization("o0"), c.organization("o1")}
	live := map[string]model{}     // what the portal must let in, by id
	closed := map[string]int64{}   // the highest version closed, by id
	latest := map[string]int64{}   // the CRM's version, by id
	session := map[string]string{} // by address
	org := func(id string) string { return "o" + id[1:2] }
	mail := func(id string) string { return "g" + id[3:] + "@x.example" }
	ids := []string{"m0-0", "m0-1", "m0-2", "m1-0", "m1-1"} // guest 0 and 1 are in both
	records := func(set map[string]model) []Record {
		out := append([]Record{}, orgs...)
		for id, m := range set {
			out = append(out, c.member(id, org(id), mail(id), m.version, m.until))
		}
		return out
	}
	var old []Delivery
	c.deliver(records(live)...)
	for step := range 80 {
		id := ids[rnd.IntN(len(ids))]
		switch what := rnd.IntN(7); what {
		case 0, 1: // the CRM opens, extends or repeats
			next := maps.Clone(live)
			if rnd.IntN(3) > 0 || next[id].version == 0 {
				latest[id]++
			}
			next[id] = model{latest[id], now.Add(time.Duration(1+rnd.IntN(72)) * time.Hour)}
			d := c.delivery(records(next)...)
			err := s.Reconcile(t.Context(), projection.CRM, d)
			if latest[id] <= closed[id] {
				if !errors.Is(err, ErrRevoked) {
					t.Fatalf("step %d: %s came back at version %d, closed at %d: %v", step, id, latest[id], closed[id], err)
				}
				break
			}
			if err != nil {
				t.Fatalf("step %d: %v", step, err)
			}
			old = append(old, d)
			c.mark++
			live = next
			c.records = map[string]Record{}
			for _, r := range d.Put {
				c.records[string(r.Kind)+r.Key] = r
			}
		case 2: // it closes by a call, perhaps a delayed one
			v := max(1, latest[id]-int64(rnd.IntN(2)))
			if err := s.Revoke(t.Context(), Revocation{id, v}); err != nil {
				t.Fatal(err)
			}
			closed[id] = max(closed[id], v, live[id].version)
			delete(live, id)
			delete(c.records, string(projection.Member)+id)
		case 3: // a message from the past arrives
			if len(old) > 0 {
				d := old[rnd.IntN(len(old))]
				if err := s.Reconcile(t.Context(), projection.CRM, d); !errors.Is(err, ErrOtherBase) {
					t.Fatalf("step %d: an old delivery: %v", step, err)
				}
			}
		case 4: // time passes, and the CRM reports that all is as it was
			now = now.Add(time.Duration(rnd.IntN(30)) * time.Hour)
			c.deliver(records(live)...)
		default: // a guest signs in
			code, err := s.NewCode(t.Context(), browser(mail(id)), mail(id))
			if _, often := errors.AsType[*TooOftenError](err); often {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			secret, err := s.SignIn(t.Context(), browser(mail(id)), code, session[mail(id)])
			if (err == nil) != opens(live, mail(id), mail, now) {
				t.Fatalf("step %d: %s signs in: %v; the model has %v", step, mail(id), err, live)
			}
			if err == nil {
				session[mail(id)] = secret
			}
		}
		for _, id := range ids {
			secret, signedIn := session[mail(id)]
			if !signedIn {
				continue
			}
			err := s.sees(t, secret, org(id))
			m, member := live[id]
			may := member && m.until.After(now)
			if err != nil && !errors.Is(err, ErrNotFound) {
				t.Fatal(err)
			}
			if err == nil && !may {
				t.Fatalf("step %d: %s reads %s without an open membership; the model has %v, closed %v", step, mail(id), org(id), live, closed)
			}
		}
	}
}

func opens(live map[string]model, address string, mail func(string) string, now time.Time) bool {
	for id, m := range live {
		if mail(id) == address && m.until.After(now) {
			return true
		}
	}
	return false
}
