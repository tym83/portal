package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tym83/portal/internal/projection"
)

// membersScope names the reconciliation of the guests' memberships.
const membersScope = "members"

// FreshFor is how long guests are let in after a complete reconciliation. A
// portal the CRM cannot reach must not keep open what was closed there.
const FreshFor = 15 * time.Minute

// The refusals of a reconciliation. After the first three nothing of it is
// applied; a bad record is left out, and the others are applied.
var (
	// ErrOtherBase is a delivery computed for another state than the one
	// this portal is in.
	ErrOtherBase = errors.New("the delivery was made for another state of this portal")
	// ErrRevoked is a delivery that would open what is closed here.
	ErrRevoked = errors.New("the delivery opens an access that is closed here")
	// ErrIncomplete is a delivery after which the portal does not hold what
	// the application expects.
	ErrIncomplete = errors.New("the portal does not hold what the delivery expects")
	// ErrBadRecord is a record outside of the approved shape.
	ErrBadRecord = errors.New("the record is refused")
)

// Standing is where the last complete reconciliation left this portal.
type Standing struct {
	Mark     string
	Revision int64
	// CompletedAt is zero before the first one.
	CompletedAt time.Time
}

// Record is a projection as its owner delivers it. Hash is of the body's
// bytes; Version counts for memberships only.
type Record struct {
	Kind         projection.Kind
	Key          string
	Organization string
	Version      int64
	Hash         string
	Body         []byte
}

// Removal takes a projection away; Version is the one it is closed at.
type Removal struct {
	Kind    projection.Kind
	Key     string
	Version int64
}

// Delivery is one reconciliation of the organizations and their members.
type Delivery struct {
	// Base is the mark the differences were computed for, Mark the one this
	// portal has afterwards.
	Base, Mark string
	Revision   int64
	Put        []Record
	Remove     []Removal
	// Expect are the digests of what the portal must hold in the end.
	Expect map[projection.Kind]string
}

// Refusal is a record that was left out of a delivery, with the reason,
// which holds no value of the record. An earlier copy of it stays.
type Refusal struct {
	Kind   projection.Kind
	Key    string
	Reason string
}

// delivered are the kinds a delivery carries; an organization is written
// before its members and removed after them.
var delivered = []projection.Kind{projection.Organization, projection.Member}

// MemberEntry is a membership as its owner compares it.
type MemberEntry struct {
	Key     string
	Hash    string
	Version int64
	// JoinedAt is the first sign-in, zero before it.
	JoinedAt time.Time
}

// Revocation closes a membership at a version and all the lower ones.
type Revocation struct {
	Membership string
	Version    int64
}

// Standing reads the last complete reconciliation.
func (s *Store) Standing(ctx context.Context) (Standing, error) {
	return standing(ctx, s.db)
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func standing(ctx context.Context, q querier) (Standing, error) {
	var x Standing
	var at int64
	err := q.QueryRowContext(ctx, `SELECT mark, revision, completed_at FROM reconciliations WHERE scope = ?`, membersScope).Scan(&x.Mark, &x.Revision, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return Standing{}, nil
	}
	if err != nil {
		return x, fmt.Errorf("reconciliation: %w", err)
	}
	x.CompletedAt = time.Unix(at, 0)
	return x, nil
}

// Members lists the memberships this portal holds, by key.
func (s *Store) Members(ctx context.Context) ([]MemberEntry, error) {
	return collect(ctx, s.db, func(rows *sql.Rows) (MemberEntry, error) {
		var x MemberEntry
		var joined sql.NullInt64
		if err := rows.Scan(&x.Key, &x.Hash, &x.Version, &joined); err != nil {
			return x, fmt.Errorf("membership: %w", err)
		}
		if joined.Valid {
			x.JoinedAt = time.Unix(joined.Int64, 0)
		}
		return x, nil
	}, `SELECT p.key, p.hash, m.version, j.joined_at FROM projections p JOIN memberships m ON m.id = p.key
		LEFT JOIN joins j ON j.membership = m.id WHERE p.kind = ? ORDER BY p.key`, string(projection.Member))
}

// Revocations lists what was closed here, by membership.
func (s *Store) Revocations(ctx context.Context) ([]Revocation, error) {
	return collect(ctx, s.db, func(rows *sql.Rows) (Revocation, error) {
		var x Revocation
		if err := rows.Scan(&x.Membership, &x.Version); err != nil {
			return x, fmt.Errorf("revocation: %w", err)
		}
		return x, nil
	}, `SELECT membership, version FROM revocations ORDER BY membership`)
}

// Published is the body of a projection for the application that wrote it.
func (s *Store) Published(ctx context.Context, a projection.App, k projection.Kind, key string) ([]byte, error) {
	var body []byte
	err := s.db.QueryRowContext(ctx, `SELECT body FROM projections WHERE owner = ? AND kind = ? AND key = ?`, string(a), string(k), key).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("projection: %w", err)
	}
	return body, nil
}

func collect[T any](ctx context.Context, q querier, scan func(*sql.Rows) (T, error), query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	list := []T{}
	for rows.Next() {
		x, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("list: %w", err)
		}
		list = append(list, x)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	return list, nil
}

// change runs fn in a transaction, which is rolled back when fn fails.
func (s *Store) change(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	if err := fn(tx); err != nil {
		return errors.Join(err, ignoreDone(tx.Rollback()))
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func ignoreDone(err error) error {
	if errors.Is(err, sql.ErrTxDone) {
		return nil
	}
	return err
}

func run(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	return nil
}

// Reconcile applies a delivery in one transaction. Afterwards the portal
// holds what the application expects, except the records it returns, which
// it could not take: one name that does not fit must not shut every guest
// out. Guests are let in for another quarter of an hour.
func (s *Store) Reconcile(ctx context.Context, a projection.App, d Delivery) ([]Refusal, error) {
	var left []Record
	var refused []Refusal
	err := s.change(ctx, func(tx *sql.Tx) error {
		at, err := standing(ctx, tx)
		if err != nil {
			return err
		}
		if at.Mark != d.Base {
			return ErrOtherBase
		}
		left, refused, err = s.applyDelivery(ctx, tx, a, d)
		if err != nil {
			return err
		}
		for _, k := range delivered {
			sum, err := digestOf(ctx, tx, a, k, left)
			if err != nil {
				return err
			}
			if sum != d.Expect[k] {
				return fmt.Errorf("%w: %s", ErrIncomplete, k)
			}
		}
		return run(ctx, tx, `INSERT INTO reconciliations (scope, completed_at, mark, revision) VALUES (?, ?, ?, ?)
			ON CONFLICT (scope) DO UPDATE SET completed_at = excluded.completed_at, mark = excluded.mark, revision = excluded.revision`,
			membersScope, s.now().Unix(), d.Mark, d.Revision)
	})
	if err != nil {
		return nil, err
	}
	// The mark first: if emptying the log fails, the application tries
	// again, and it must not be told that it is behind.
	now := s.now()
	s.completed.Store(&now)
	if len(d.Remove) == 0 {
		return refused, nil
	}
	return refused, s.flush(ctx)
}

// applyDelivery writes the differences: members leave before their
// organizations, and organizations come before their members. It returns the
// records it left out.
func (s *Store) applyDelivery(ctx context.Context, tx *sql.Tx, a projection.App, d Delivery) ([]Record, []Refusal, error) {
	for _, r := range d.Put {
		if !slices.Contains(delivered, r.Kind) {
			return nil, nil, fmt.Errorf("%w: the kind %q is not delivered this way", ErrBadRecord, r.Kind)
		}
	}
	var left []Record
	var refused []Refusal
	place := func(k projection.Kind) int { return slices.Index(delivered, k) }
	for _, r := range slices.SortedStableFunc(slices.Values(d.Remove), func(a, b Removal) int { return place(b.Kind) - place(a.Kind) }) {
		if err := s.remove(ctx, tx, a, r); err != nil {
			return nil, nil, err
		}
	}
	for _, r := range slices.SortedStableFunc(slices.Values(d.Put), func(a, b Record) int { return place(a.Kind) - place(b.Kind) }) {
		err := s.put(ctx, tx, a, r)
		if errors.Is(err, ErrBadRecord) {
			left = append(left, r)
			refused = append(refused, Refusal{r.Kind, r.Key, reason(err)})
			continue
		}
		if err != nil {
			return nil, nil, err
		}
	}
	return left, refused, nil
}

// reason is a refusal of a record in one line.
func reason(err error) string {
	return strings.ReplaceAll(strings.TrimPrefix(err.Error(), ErrBadRecord.Error()+": "), "\n", "; ")
}

func (s *Store) remove(ctx context.Context, tx *sql.Tx, a projection.App, r Removal) error {
	if r.Kind == projection.Member {
		return s.closeMembership(ctx, tx, Revocation{r.Key, r.Version})
	}
	return run(ctx, tx, `DELETE FROM projections WHERE owner = ? AND kind = ? AND key = ?`, string(a), string(r.Kind), r.Key)
}

// put writes a record. It returns ErrBadRecord only before it has written
// anything, so that the transaction can go on without the record.
func (s *Store) put(ctx context.Context, tx *sql.Tx, a projection.App, r Record) error {
	if projection.Hash(r.Body) != r.Hash {
		return fmt.Errorf("%w: %s has another hash than its body", ErrBadRecord, r.Kind)
	}
	if r.Kind == projection.Member {
		return s.putMember(ctx, tx, a, r)
	}
	return s.putOrganization(ctx, tx, a, r)
}

func (s *Store) putOrganization(ctx context.Context, tx *sql.Tx, a projection.App, r Record) error {
	if _, err := projection.ParseOrganization(r.Body); err != nil {
		return fmt.Errorf("%w: organization: %w", ErrBadRecord, err)
	}
	if r.Key == "" || r.Organization != r.Key || r.Version != 0 {
		return fmt.Errorf("%w: an organization is its own organization and has no version", ErrBadRecord)
	}
	return s.putProjection(ctx, tx, a, r)
}

func (s *Store) putProjection(ctx context.Context, tx *sql.Tx, a projection.App, r Record) error {
	return run(ctx, tx, `INSERT INTO projections (kind, key, owner, organization, hash, body, received_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (kind, key) DO UPDATE SET organization = excluded.organization, hash = excluded.hash, body = excluded.body, received_at = excluded.received_at`,
		string(r.Kind), r.Key, string(a), r.Organization, r.Hash, string(r.Body), s.now().Unix())
}

func (s *Store) putMember(ctx context.Context, tx *sql.Tx, a projection.App, r Record) error {
	m, err := projection.ParseMember(r.Body)
	if err != nil {
		return fmt.Errorf("%w: member: %w", ErrBadRecord, err)
	}
	if r.Key == "" || r.Version < 1 {
		return fmt.Errorf("%w: a member needs a key and a version", ErrBadRecord)
	}
	expires, err := m.Expires()
	if err != nil {
		return fmt.Errorf("%w: member: %w", ErrBadRecord, err)
	}
	if err := s.checkMember(ctx, tx, r, m); err != nil {
		return err
	}
	guest, err := s.guest(ctx, tx, m.Email)
	if err != nil {
		return err
	}
	if err := run(ctx, tx, `INSERT INTO memberships (id, guest, organization, role, expires_at, version) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET role = excluded.role, expires_at = excluded.expires_at, version = excluded.version`,
		r.Key, guest, r.Organization, m.Role, expires.Unix(), r.Version); err != nil {
		return err
	}
	if m.State == projection.Invited {
		if err := run(ctx, tx, `INSERT INTO invitations (membership, next_at) VALUES (?, ?) ON CONFLICT DO NOTHING`, r.Key, s.now().Unix()); err != nil {
			return err
		}
	}
	return s.putProjection(ctx, tx, a, r)
}

// checkMember refuses what must never happen to a membership: to come back
// after it was closed, to go to a lower version, to change its address or
// its organization.
func (s *Store) checkMember(ctx context.Context, tx *sql.Tx, r Record, m projection.MemberRecord) error {
	var known bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM projections WHERE kind = ? AND key = ?)`,
		string(projection.Organization), r.Organization).Scan(&known); err != nil {
		return fmt.Errorf("organization: %w", err)
	}
	if !known {
		return fmt.Errorf("%w: a member of an organization that is not here", ErrBadRecord)
	}
	var closed sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT max(version) FROM revocations WHERE membership = ?`, r.Key).Scan(&closed); err != nil {
		return fmt.Errorf("revocation: %w", err)
	}
	if closed.Valid && r.Version <= closed.Int64 {
		return ErrRevoked
	}
	var version int64
	var organization, email string
	err := tx.QueryRowContext(ctx, `SELECT m.version, m.organization, g.email FROM memberships m JOIN guests g ON g.id = m.guest WHERE m.id = ?`, r.Key).
		Scan(&version, &organization, &email)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return s.checkAlone(ctx, tx, r, m)
	case err != nil:
		return fmt.Errorf("membership: %w", err)
	case r.Version < version:
		return fmt.Errorf("%w: a lower version of a membership", ErrBadRecord)
	case r.Organization != organization || m.Email != email:
		return fmt.Errorf("%w: a membership keeps its address and organization", ErrBadRecord)
	}
	return nil
}

// checkAlone refuses a second membership of one guest in an organization.
func (s *Store) checkAlone(ctx context.Context, tx *sql.Tx, r Record, m projection.MemberRecord) error {
	var taken bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM memberships m JOIN guests g ON g.id = m.guest WHERE m.organization = ? AND g.email = ?)`,
		r.Organization, m.Email).Scan(&taken); err != nil {
		return fmt.Errorf("membership: %w", err)
	}
	if taken {
		return fmt.Errorf("%w: the address has another membership of the organization", ErrBadRecord)
	}
	return nil
}

// guest finds the guest of an address or makes one.
func (s *Store) guest(ctx context.Context, tx *sql.Tx, email string) (string, error) {
	if err := run(ctx, tx, `INSERT INTO guests (id, email, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, rand.Text(), email, s.now().Unix()); err != nil {
		return "", err
	}
	var id string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM guests WHERE email = ?`, email).Scan(&id); err != nil {
		return "", fmt.Errorf("guest: %w", err)
	}
	return id, nil
}

// digestOf sums up what the portal holds of a kind, with the records it left
// out as they were delivered: the application knows of those, and anything
// else that is missing or left over still shows.
func digestOf(ctx context.Context, tx *sql.Tx, a projection.App, k projection.Kind, left []Record) (string, error) {
	type row struct {
		key, hash string
		version   int64
	}
	list, err := collect(ctx, tx, func(rows *sql.Rows) (row, error) {
		var x row
		if err := rows.Scan(&x.key, &x.version, &x.hash); err != nil {
			return x, fmt.Errorf("digest: %w", err)
		}
		return x, nil
	}, `SELECT p.key, coalesce(m.version, 0), p.hash FROM projections p LEFT JOIN memberships m ON p.kind = ? AND m.id = p.key
		WHERE p.owner = ? AND p.kind = ? ORDER BY p.key`, string(projection.Member), string(a), string(k))
	if err != nil {
		return "", err
	}
	for _, r := range left {
		if r.Kind != k {
			continue
		}
		list = slices.DeleteFunc(list, func(x row) bool { return x.key == r.Key })
		list = append(list, row{r.Key, r.Hash, r.Version})
	}
	slices.SortFunc(list, func(a, b row) int { return strings.Compare(a.key, b.key) })
	var d projection.Digest
	for _, x := range list {
		d.Add(x.key, x.version, x.hash)
	}
	return d.Sum(), nil
}

// Revoke closes a membership at once, whatever state the rest is in. The
// guest is out when it returns: their sessions go with their last
// membership, and every read checks the revocation.
func (s *Store) Revoke(ctx context.Context, r Revocation) error {
	if r.Membership == "" || r.Version < 1 {
		return fmt.Errorf("%w: a revocation needs a membership and a version", ErrBadRecord)
	}
	if err := s.change(ctx, func(tx *sql.Tx) error { return s.closeMembership(ctx, tx, r) }); err != nil {
		return err
	}
	return s.flush(ctx)
}

// closeMembership closes a membership at the given version or at its own, whichever
// is higher: a delayed or repeated call closes what is here, and nothing
// lowers a mark that is already set.
func (s *Store) closeMembership(ctx context.Context, tx *sql.Tx, r Revocation) error {
	for _, q := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO revocations (membership, version, revoked_at)
			VALUES (?1, max(?2, coalesce((SELECT version FROM memberships WHERE id = ?1), 0)), ?3)
			ON CONFLICT (membership) DO UPDATE SET version = max(version, excluded.version)`, []any{r.Membership, r.Version, s.now().Unix()}},
		{`DELETE FROM projections WHERE kind = ? AND key = ?`, []any{string(projection.Member), r.Membership}},
		{`DELETE FROM memberships WHERE id = ?`, []any{r.Membership}},
		{`DELETE FROM guests WHERE NOT EXISTS (SELECT 1 FROM memberships m WHERE m.guest = guests.id)`, nil},
	} {
		if err := run(ctx, tx, q.query, q.args...); err != nil {
			return err
		}
	}
	return nil
}

// flush moves the write-ahead log into the database and empties it, so that
// no copy of what a closing deleted stays there. The closing itself is on
// the disk since its commit, which syncs the log (see dsn).
func (s *Store) flush(ctx context.Context) error {
	var busy, frames, moved int
	if err := s.db.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &frames, &moved); err != nil {
		return fmt.Errorf("checkpoint: %w", err)
	}
	if busy != 0 {
		return errors.New("checkpoint: the log is in use")
	}
	return nil
}

// Profile is what a guest sees of their organization and of themselves.
type Profile struct {
	Organization projection.OrganizationRecord
	Member       projection.MemberRecord
}

// Profile reads the space's organization and the guest's own membership.
func (p *Space) Profile(ctx context.Context) (Profile, error) {
	var x Profile
	raw, err := p.Projection(ctx, projection.Organization, p.Organization())
	if err != nil {
		return x, err
	}
	if err := json.Unmarshal(raw, &x.Organization); err != nil {
		return x, fmt.Errorf("organization: %w", err)
	}
	if raw, err = p.Projection(ctx, projection.Member, p.membership); err != nil {
		return x, err
	}
	if err := json.Unmarshal(raw, &x.Member); err != nil {
		return x, fmt.Errorf("member: %w", err)
	}
	return x, nil
}
