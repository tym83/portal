package store

import (
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/projection"
)

// TestEveryCommitIsSynced: each connection of the pool syncs the log at
// every commit, so what was answered survives a loss of power.
func TestEveryCommitIsSynced(t *testing.T) {
	const full = 2
	s := opened(t, t.TempDir())
	var held []*sql.Conn
	for range 5 { // taken at the same time, so they are five of them
		c, err := s.db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
		var level int
		if err := c.QueryRowContext(t.Context(), `PRAGMA synchronous`).Scan(&level); err != nil || level != full {
			t.Errorf("synchronous is %d, %v", level, err)
		}
	}
	for _, c := range held {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	}
}

// TestSuddenStop copies the files at the moment a closing was answered,
// without closing the database, and opens the copy: the closing is in them,
// and the session and the code are gone for good. That the files are on the
// disk by then is what TestEveryCommitIsSynced is about.
func TestSuddenStop(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	s, err := Open(t.Context(), dir, face.Client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	c := newCRM(t, s)
	until := now.Add(24 * time.Hour)
	organization, anna, boris := c.organization("acme"), c.member("m-anna", "acme", annaMail, 1, until), c.member("m-boris", "acme", borisMail, 1, until)
	c.deliver(organization, anna, boris)
	secret := s.enterAs(t, "phone", annaMail)
	used, err := s.NewCode(t.Context(), browser("laptop"), borisMail)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignIn(t.Context(), browser("laptop"), used, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke(t.Context(), Revocation{"m-anna", 2}); err != nil {
		t.Fatal(err)
	}
	copied := t.TempDir()
	for _, name := range []string{databaseFile, databaseFile + "-wal"} {
		duplicate(t, filepath.Join(dir, name), filepath.Join(copied, name))
	}

	after, err := Open(t.Context(), copied, face.Client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = after.Close() })
	c.s = after
	if got, err := after.Revocations(t.Context()); err != nil || len(got) != 1 || got[0] != (Revocation{"m-anna", 2}) {
		t.Errorf("the closings are %v, %v", got, err)
	}
	if _, err := after.Reconcile(t.Context(), projection.CRM, c.delivery(organization, anna, boris)); !errors.Is(err, ErrRevoked) {
		t.Errorf("the old list opens the closed access: %v", err)
	}
	delete(c.records, string(projection.Member)+"m-anna")
	c.deliver(organization, boris)
	if err := after.sees(t, secret, "acme"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the closed session: %v", err)
	}
	if _, err := after.SignIn(t.Context(), browser("laptop"), used, ""); !errors.Is(err, ErrNoCode) {
		t.Errorf("the used code: %v", err)
	}
}

func duplicate(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}
