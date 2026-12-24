package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"
)

type step struct {
	number int
	sql    string
}

// readSteps reads the migrations, NNNN_name.sql, which are numbered from 1
// without gaps.
func readSteps(files fs.FS) ([]step, error) {
	names, err := fs.Glob(files, "migrations/*.sql")
	if err != nil {
		return nil, fmt.Errorf("migrations: %w", err)
	}
	steps := make([]step, 0, len(names))
	for i, name := range names {
		number, _, _ := strings.Cut(path.Base(name), "_")
		if n, err := strconv.Atoi(number); err != nil || n != i+1 {
			return nil, fmt.Errorf("migration %s is out of order: number %d is expected", name, i+1)
		}
		raw, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, fmt.Errorf("migrations: %w", err)
		}
		steps = append(steps, step{number: i + 1, sql: string(raw)})
	}
	return steps, nil
}

func (s *Store) pragma(ctx context.Context, name string) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, "PRAGMA "+name).Scan(&n); err != nil {
		return 0, fmt.Errorf("database: %w", err)
	}
	return n, nil
}

// migrate applies the steps the data has not had yet, each in a transaction
// together with the new format number.
func (s *Store) migrate(ctx context.Context, files fs.FS) error {
	steps, err := readSteps(files)
	if err != nil {
		return err
	}
	if s.format, err = s.pragma(ctx, "user_version"); err != nil {
		return err
	}
	id, err := s.pragma(ctx, "application_id")
	switch {
	case err != nil:
		return err
	case s.format > 0 && id != applicationID:
		return errors.New("the database is not a portal's")
	case s.format > len(steps):
		return fmt.Errorf("%w: format %d, this version knows %d", ErrNewerFormat, s.format, len(steps))
	}
	for _, x := range steps[s.format:] {
		if err := s.apply(ctx, x); err != nil {
			return fmt.Errorf("migration %d: %w", x.number, err)
		}
		s.format = x.number
	}
	return nil
}

func (s *Store) apply(ctx context.Context, x step) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	// PRAGMA takes no parameters; both values are numbers of ours.
	script := fmt.Sprintf("%s\nPRAGMA application_id = %d;\nPRAGMA user_version = %d;", x.sql, applicationID, x.number)
	if _, err := tx.ExecContext(ctx, script); err != nil {
		return errors.Join(fmt.Errorf("apply: %w", err), tx.Rollback())
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}
