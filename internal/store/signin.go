package store

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/projection"
)

// The life of a code.
const (
	CodeLife   = 10 * time.Minute
	CodeDigits = 8
	CodeTries  = 5
)

// The refusals of a code.
var (
	// ErrWrongCode is a code that does not match, or the right code of an
	// address nobody invited: the two are not told apart.
	ErrWrongCode = errors.New("the code is wrong")
	// ErrNoCode is a browser without a code that can still be used: it
	// asked for none, the code is too old, was used, or was guessed at too
	// often.
	ErrNoCode = errors.New("there is no code to enter")
)

// TooOftenError is a limit that is used up.
type TooOftenError struct{ Wait time.Duration }

func (e *TooOftenError) Error() string { return "too many requests; again in " + e.Wait.String() }

// The limits. A stranger's requests for a guest's address count against the
// stranger's own network, so they do not use up the guest's, and a browser
// the guest signed in from has a reserve of its own.
func reserve(browser, email string) []Limit {
	pair := browser + " " + email
	return []Limit{{"code-known", pair, 3, 15 * time.Minute}, {"code-known-day", pair, 20, 24 * time.Hour}}
}

func strangers(browser, email, network string) []Limit {
	return []Limit{
		{"code-pair", browser + " " + email, 3, 15 * time.Minute},
		{"code-address", email + " " + network, 12, time.Hour},
		// Against a flood of letters from many networks. It is the only
		// limit strangers share with a guest who is new here. A code that
		// was sent before stays good when it is reached: it is refused
		// here, before the browser's code is replaced.
		{"code-mailbox", email, 60, time.Hour},
		{"code-network", network, 30, 15 * time.Minute},
	}
}

// tries bounds the codes a network enters. A browser that is known needs no
// such limit: five tries a code, and its codes are counted.
func tries(network string) []Limit {
	return []Limit{{"try-network", network, 100, 15 * time.Minute}}
}

// Browser is a visitor's browser: the secret of its cookie and the network
// it comes from.
type Browser struct {
	Secret  string
	Network string
}

func (b Browser) id() string { return hashSecret(b.Secret) }

// hashSecret is how a cookie's value is kept: the file alone opens nothing.
func hashSecret(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// NewSecret makes the value of a cookie.
func NewSecret() string { return rand.Text() + rand.Text() }

func newCode() (string, error) {
	limit := new(big.Int).Exp(big.NewInt(10), big.NewInt(CodeDigits), nil)
	n, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return "", fmt.Errorf("code: %w", err)
	}
	return fmt.Sprintf("%0*d", CodeDigits, n), nil
}

// seal is the code as it is kept: bound to the browser and the address,
// under a key that dies with the process.
func (s *Store) seal(browser, email, code string) []byte {
	mac := hmac.New(sha256.New, s.codeKey)
	mac.Write([]byte(browser + "\x00" + email + "\x00" + code))
	return mac.Sum(nil)
}

// known reports a browser from which the guest of an address signed in
// before.
func known(ctx context.Context, q querier, browser, email string) (bool, error) {
	var yes bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM known_browsers k JOIN guests g ON g.id = k.guest WHERE k.browser = ? AND g.email = ?)`, browser, email).Scan(&yes)
	if err != nil {
		return false, fmt.Errorf("browser: %w", err)
	}
	return yes, nil
}

// NewCode makes the code for an address and a browser; it replaces the one
// the browser had. It does the same for every address, and it does not look
// whether somebody was invited: MayEnter tells that later, away from the
// visitor's request.
func (s *Store) NewCode(ctx context.Context, b Browser, email string) (string, error) {
	code, err := newCode()
	if err != nil {
		return "", err
	}
	id := b.id()
	var wait time.Duration
	err = s.change(ctx, func(tx *sql.Tx) error {
		again, err := known(ctx, tx, id, email)
		if err != nil {
			return err
		}
		limits := strangers(id, email, b.Network)
		if again {
			limits = reserve(id, email)
		}
		if wait, err = s.allow(ctx, tx, limits...); err != nil || wait > 0 {
			return err
		}
		return run(ctx, tx, `INSERT INTO challenges (browser, email, code, expires_at, tries) VALUES (?, ?, ?, ?, 0)
			ON CONFLICT (browser) DO UPDATE SET email = excluded.email, code = excluded.code, expires_at = excluded.expires_at, tries = 0`,
			id, email, s.seal(id, email, code), s.now().Add(CodeLife).Unix())
	})
	if err == nil && wait > 0 {
		err = &TooOftenError{wait}
	}
	if err != nil {
		return "", err
	}
	return code, nil
}

// MayEnter reports whether an address has an open membership now.
func (s *Store) MayEnter(ctx context.Context, email string) (bool, error) {
	if err := s.Fresh(); err != nil {
		return false, err
	}
	return s.invited(ctx, s.db, email)
}

func (s *Store) invited(ctx context.Context, q querier, email string) (bool, error) {
	var yes bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM memberships m JOIN guests g ON g.id = m.guest WHERE g.email = ? AND `+open+`)`,
		email, s.now().Unix()).Scan(&yes)
	if err != nil {
		return false, fmt.Errorf("membership: %w", err)
	}
	return yes, nil
}

// SignIn trades a code for a session and returns the secret of its cookie.
// Every call uses up a try before the code is compared, so tries made at
// the same moment count too. The browser's previous session ends.
func (s *Store) SignIn(ctx context.Context, b Browser, code, previous string) (string, error) {
	id := b.id()
	secret := NewSecret()
	var refusal error
	err := s.change(ctx, func(tx *sql.Tx) error {
		var email string
		var sealed []byte
		err := tx.QueryRowContext(ctx, `UPDATE challenges SET tries = tries + 1 WHERE browser = ? AND expires_at > ? AND tries < ? RETURNING email, code`,
			id, s.now().Unix(), CodeTries).Scan(&email, &sealed)
		if errors.Is(err, sql.ErrNoRows) {
			refusal = ErrNoCode
			return nil
		}
		if err != nil {
			return fmt.Errorf("code: %w", err)
		}
		again, err := known(ctx, tx, id, email)
		if err != nil {
			return err
		}
		var limits []Limit
		if !again {
			limits = tries(b.Network)
		}
		wait, err := s.allow(ctx, tx, limits...)
		if err != nil {
			return err
		}
		if wait > 0 {
			refusal = &TooOftenError{wait}
			// Nothing was compared, so others in this network do not use
			// up the tries of the guest's code.
			return run(ctx, tx, `UPDATE challenges SET tries = tries - 1 WHERE browser = ?`, id)
		}
		right := hmac.Equal(sealed, s.seal(id, email, code))
		invited, err := s.invited(ctx, tx, email)
		if err != nil {
			return err
		}
		if !right || !invited {
			refusal = ErrWrongCode
			return nil
		}
		return s.start(ctx, tx, id, email, secret, previous)
	})
	if err := errors.Join(err, refusal); err != nil {
		return "", err
	}
	return secret, nil
}

// start opens a session and notes what the sign-in means elsewhere.
func (s *Store) start(ctx context.Context, tx *sql.Tx, browser, email, secret, previous string) error {
	now := s.now()
	var guest string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM guests WHERE email = ?`, email).Scan(&guest); err != nil {
		return fmt.Errorf("guest: %w", err)
	}
	for _, q := range []struct {
		query string
		args  []any
	}{
		{`DELETE FROM challenges WHERE browser = ?`, []any{browser}},
		{`DELETE FROM sessions WHERE id = ?`, []any{hashSecret(previous)}},
		{`INSERT INTO sessions (id, guest, signed_in_at, expires_at) VALUES (?, ?, ?, ?)`, []any{hashSecret(secret), guest, now.Unix(), now.Add(face.SessionLife).Unix()}},
		{`INSERT INTO known_browsers (browser, guest, seen_at) VALUES (?, ?, ?) ON CONFLICT (browser, guest) DO UPDATE SET seen_at = excluded.seen_at`, []any{browser, guest, now.Unix()}},
		{`INSERT INTO joins (membership, joined_at) SELECT m.id, ? FROM memberships m WHERE m.guest = ? AND ` + open + ` ON CONFLICT DO NOTHING`, []any{now.Unix(), guest, now.Unix()}},
	} {
		if err := run(ctx, tx, q.query, q.args...); err != nil {
			return err
		}
	}
	return nil
}

// Guest is a signed-in person.
type Guest struct {
	id    string
	Email string
}

// Session finds the guest of a session; ErrNotFound when it ended. It does
// not say that the guest may see anything: a space does.
func (s *Store) Session(ctx context.Context, secret string) (Guest, error) {
	if err := s.Fresh(); err != nil {
		return Guest{}, err
	}
	var g Guest
	err := s.db.QueryRowContext(ctx, `SELECT g.id, g.email FROM sessions x JOIN guests g ON g.id = x.guest WHERE x.id = ? AND x.expires_at > ?
		AND EXISTS (SELECT 1 FROM memberships m WHERE m.guest = g.id AND `+open+`)`, hashSecret(secret), s.now().Unix(), s.now().Unix()).Scan(&g.id, &g.Email)
	if errors.Is(err, sql.ErrNoRows) {
		return Guest{}, ErrNotFound
	}
	if err != nil {
		return Guest{}, fmt.Errorf("session: %w", err)
	}
	return g, nil
}

// SignOut ends a session.
func (s *Store) SignOut(ctx context.Context, secret string) error {
	return s.change(ctx, func(tx *sql.Tx) error {
		return run(ctx, tx, `DELETE FROM sessions WHERE id = ?`, hashSecret(secret))
	})
}

// Spaces are the organizations a guest may enter now, by key.
func (s *Store) Spaces(ctx context.Context, g Guest) ([]*Space, error) {
	keys, err := collect(ctx, s.db, func(rows *sql.Rows) (string, error) {
		var k string
		if err := rows.Scan(&k); err != nil {
			return "", fmt.Errorf("organization: %w", err)
		}
		return k, nil
	}, `SELECT m.organization FROM memberships m WHERE m.guest = ? AND `+open+` ORDER BY m.organization`, g.id, s.now().Unix())
	if err != nil {
		return nil, err
	}
	list := make([]*Space, 0, len(keys))
	for _, k := range keys {
		p, err := s.Enter(ctx, g.id, k)
		if errors.Is(err, ErrNotFound) {
			continue // closed a moment ago
		}
		if err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, nil
}

// Space opens one organization for a guest.
func (s *Store) Space(ctx context.Context, g Guest, organization string) (*Space, error) {
	return s.Enter(ctx, g.id, organization)
}

// Letter is an invitation to send.
type Letter struct {
	Membership   string
	Email        string
	Organization projection.OrganizationRecord
}

// Invitation is the next invitation to send, ErrNotFound when none waits.
// Only an open membership has one. A try counts from the moment it is
// taken, and the next one comes later each time.
func (s *Store) Invitation(ctx context.Context) (Letter, error) {
	var x Letter
	if err := s.Fresh(); err != nil {
		return x, err
	}
	var body []byte
	err := s.change(ctx, func(tx *sql.Tx) error {
		now := s.now().Unix()
		err := tx.QueryRowContext(ctx, `SELECT m.id, g.email, p.body FROM invitations i JOIN memberships m ON m.id = i.membership JOIN guests g ON g.id = m.guest
			JOIN projections p ON p.kind = ? AND p.key = m.organization
			WHERE i.sent_at IS NULL AND i.next_at <= ? AND `+open+` ORDER BY i.next_at LIMIT 1`, string(projection.Organization), now, now).Scan(&x.Membership, &x.Email, &body)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("invitation: %w", err)
		}
		return run(ctx, tx, `UPDATE invitations SET tries = tries + 1, next_at = ? + min(3600, 30 << min(tries, 7)) WHERE membership = ?`, now, x.Membership)
	})
	if err != nil {
		return x, err
	}
	x.Organization, err = projection.ParseOrganization(body)
	if err != nil {
		return x, fmt.Errorf("invitation: %w", err)
	}
	return x, nil
}

// Sent notes that an invitation is on its way.
func (s *Store) Sent(ctx context.Context, membership string) error {
	return s.change(ctx, func(tx *sql.Tx) error {
		return run(ctx, tx, `UPDATE invitations SET sent_at = ? WHERE membership = ?`, s.now().Unix(), membership)
	})
}

// Tidy removes what has run out: codes, sessions, counters that are full
// again and browsers not seen for a year.
func (s *Store) Tidy(ctx context.Context) error {
	now := s.now()
	return s.change(ctx, func(tx *sql.Tx) error {
		for _, q := range []struct {
			query string
			at    int64
		}{
			{`DELETE FROM challenges WHERE expires_at <= ?`, now.Unix()},
			{`DELETE FROM sessions WHERE expires_at <= ?`, now.Unix()},
			{`DELETE FROM known_browsers WHERE seen_at <= ?`, now.Add(-face.BrowserLife).Unix()},
			// The longest limit is a day, after which every counter is full.
			{`DELETE FROM rate_counters WHERE updated_at <= ?`, now.Add(-24 * time.Hour).UnixMilli()},
		} {
			if err := run(ctx, tx, q.query, q.at); err != nil {
				return err
			}
		}
		return nil
	})
}
