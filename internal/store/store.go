// Package store keeps a portal's data: a SQLite database and a directory of
// files on the process's own volume. It is the only package that may talk to
// the database (the linter refuses the import elsewhere), and it hands the
// database out to nobody.
//
// A guest's data is read only through a Space, which exists only for a
// membership (space.go). An owner application reads what it wrote through
// Inventory.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite" // the database driver

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/projection"
)

//go:embed migrations/*.sql
var migrations embed.FS

// applicationID marks a SQLite file as a portal's ("PRTL").
const applicationID = 0x5052544c

const (
	databaseFile = "portal.db"
	filesDir     = "files"
	ownerOnly    = 0o700
)

// ErrNewerFormat is a database written by a newer version of the program.
var ErrNewerFormat = errors.New("the data was written by a newer version of the program")

// Store is the open data of one face.
type Store struct {
	db     *sql.DB
	files  *os.Root
	format int
	now    func() time.Time
	// completed is the last complete reconciliation since the data was
	// opened, nil before it. The time in the database does not count: after
	// a stop it says nothing about what was closed meanwhile, and the clock
	// of a machine that lost its power may be anywhere.
	completed atomic.Pointer[time.Time]
	// codeKey seals the sign-in codes. It is never written down, so a copy
	// of the file gives no code away.
	codeKey []byte
}

// Open opens the data in a directory, creating it or bringing its format up
// to date. The data of another face or of a newer format is refused.
func Open(ctx context.Context, dir string, f face.Face) (*Store, error) {
	s, err := openWith(ctx, dir, f, migrations)
	if err != nil {
		return nil, err
	}
	if err := s.wake(ctx); err != nil {
		return nil, errors.Join(err, s.Close())
	}
	return s, nil
}

func openWith(ctx context.Context, dir string, f face.Face, steps fs.FS) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, filesDir), ownerOnly); err != nil {
		return nil, fmt.Errorf("data directory: %w", err)
	}
	files, err := os.OpenRoot(filepath.Join(dir, filesDir))
	if err != nil {
		return nil, fmt.Errorf("files directory: %w", err)
	}
	s := &Store{files: files, now: time.Now, codeKey: []byte(NewSecret())}
	if s.db, err = sql.Open("sqlite", dsn(filepath.Join(dir, databaseFile))); err != nil {
		return nil, errors.Join(fmt.Errorf("database: %w", err), files.Close())
	}
	if err := s.prepare(ctx, f, steps); err != nil {
		return nil, errors.Join(err, s.Close())
	}
	return s, nil
}

// dsn sets up every connection: a write-ahead log, so readers do not wait
// for a writer; a full sync at every commit, so that nothing the portal has
// answered for is lost with the power, the closing of an access first of
// all; enforced references; and secure_delete, which overwrites a
// deleted row, so a revoked document leaves no trace in the file.
func dsn(path string) string {
	q := url.Values{"_txlock": {"immediate"}, "_pragma": {
		"busy_timeout(5000)", "journal_mode(wal)", "synchronous(full)", "foreign_keys(1)", "secure_delete(1)", "trusted_schema(0)",
	}}
	return (&url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}).String()
}

func (s *Store) prepare(ctx context.Context, f face.Face, steps fs.FS) error {
	if err := s.migrate(ctx, steps); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO installation (id, face, created_at) VALUES (1, ?, ?) ON CONFLICT DO NOTHING`,
		string(f), s.now().Unix()); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	var owner string
	if err := s.db.QueryRowContext(ctx, `SELECT face FROM installation`).Scan(&owner); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	if owner != string(f) {
		return fmt.Errorf("the data belongs to the %s face, this process shows the %s one", owner, f)
	}
	return nil
}

// wake drops what must not outlive a stop. The codes are sealed with a key
// that is gone. The sessions go when the last reconciliation is older than
// guests are let in with, or lies ahead of the clock: this may be a restored
// copy, and it would bring back a session that was ended since.
func (s *Store) wake(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM challenges`); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	at, err := s.Standing(ctx)
	if err != nil {
		return err
	}
	if age := s.now().Sub(at.CompletedAt); age >= 0 && age <= FreshFor {
		return nil
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions`); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	return nil
}

// Close closes the data.
func (s *Store) Close() error { return errors.Join(s.db.Close(), s.files.Close()) }

// Ping reports whether the database answers.
func (s *Store) Ping(ctx context.Context) error {
	if err := s.db.PingContext(ctx); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	return nil
}

// Format is the number of the data's format: the last migration applied.
func (s *Store) Format() int { return s.format }

// Entry is a projection as its owner compares it: without the body.
type Entry struct {
	Key  string `json:"key"`
	Hash string `json:"hash"`
}

// Inventory lists the projections of a kind that an owner application wrote,
// by key, for it to compare with what should be there.
func (s *Store) Inventory(ctx context.Context, a projection.App, k projection.Kind) ([]Entry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, hash FROM projections WHERE owner = ? AND kind = ? ORDER BY key`, string(a), string(k))
	if err != nil {
		return nil, fmt.Errorf("inventory: %w", err)
	}
	defer func() { _ = rows.Close() }()
	list := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.Key, &e.Hash); err != nil {
			return nil, fmt.Errorf("inventory: %w", err)
		}
		list = append(list, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("inventory: %w", err)
	}
	return list, nil
}
