package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/tym83/portal/internal/projection"
)

// ErrNotFound is a record that does not exist or belongs to another
// organization, and a membership that is missing, closed or expired. The
// cases are not told apart: the difference would tell a guest what others
// have.
var ErrNotFound = errors.New("not found")

// ErrOutOfDate is a portal whose last complete reconciliation is too old to
// know who may still enter.
var ErrOutOfDate = errors.New("the list of guests is out of date")

// Space is what one guest may see of one organization. It is the only way
// to read a guest's data, and only Enter makes a working one, from a
// membership: the zero Space finds nothing. Every read checks the
// membership again, so closing it takes effect on the next request.
type Space struct {
	store        *Store
	membership   string
	organization string
}

// open is the condition on a row m of memberships that lets its guest in;
// its parameter is the time.
const open = `m.expires_at > ? AND NOT EXISTS (SELECT 1 FROM revocations r WHERE r.membership = m.id AND r.version >= m.version)`

// alive is the condition of a membership that lets a guest in; its
// parameters are the membership's id and the time.
const alive = `EXISTS (SELECT 1 FROM memberships m WHERE m.id = ? AND ` + open + `)`

// Fresh refuses a portal whose list of guests is out of date.
func (s *Store) Fresh(ctx context.Context) error {
	at, err := s.Standing(ctx)
	if err != nil {
		return err
	}
	if age := s.now().Sub(at.CompletedAt); at.CompletedAt.IsZero() || age > FreshFor {
		return ErrOutOfDate
	}
	return nil
}

// Enter opens the space of an organization for a guest. The guest comes from
// the session and the organization from the address of the page.
func (s *Store) Enter(ctx context.Context, guest, organization string) (*Space, error) {
	if err := s.Fresh(ctx); err != nil {
		return nil, err
	}
	p := Space{store: s}
	err := s.db.QueryRowContext(ctx, `SELECT id, organization FROM memberships WHERE guest = ? AND organization = ?`, guest, organization).
		Scan(&p.membership, &p.organization)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("membership: %w", err)
	}
	var ok bool
	if err := s.db.QueryRowContext(ctx, `SELECT `+alive, p.membership, s.now().Unix()).Scan(&ok); err != nil {
		return nil, fmt.Errorf("membership: %w", err)
	}
	if !ok {
		return nil, ErrNotFound
	}
	return &p, nil
}

// Organization is the key of the space's organization.
func (p *Space) Organization() string { return p.organization }

// Projection is the published copy of a record of this organization, as
// JSON.
func (p *Space) Projection(ctx context.Context, k projection.Kind, key string) ([]byte, error) {
	if p == nil || p.store == nil {
		return nil, ErrNotFound
	}
	if err := p.store.Fresh(ctx); err != nil {
		return nil, err
	}
	var body []byte
	err := p.store.db.QueryRowContext(ctx, `SELECT body FROM projections WHERE kind = ? AND key = ? AND organization = ? AND `+alive,
		string(k), key, p.organization, p.membership, p.store.now().Unix()).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("projection: %w", err)
	}
	return body, nil
}
