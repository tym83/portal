package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"time"
)

// Limit is how often something may happen for one key: at most Times in
// Per, refilled evenly.
type Limit struct {
	Scope string
	Key   string
	Times int
	Per   time.Duration
}

// maxCounters caps the rows of counters. A new one above the cap takes the
// place of the counter that is the least used up, which loses the least.
const maxCounters = 50_000

// counterKey hides what is counted (an address, a network): the file needs
// to recognize it, not to tell it.
func counterKey(l Limit) string {
	sum := sha256.Sum256([]byte(l.Scope + "\x00" + l.Key))
	return hex.EncodeToString(sum[:16])
}

// allow takes one from each counter, or from none when one is empty, and
// then says how long to wait. A counter holds the part that is left, from 0
// to 1, so counters of different limits compare.
func (s *Store) allow(ctx context.Context, tx *sql.Tx, limits ...Limit) (time.Duration, error) {
	now := s.now().UnixMilli()
	left := make([]float64, len(limits))
	var wait time.Duration
	for i, l := range limits {
		var part float64
		var at int64
		err := tx.QueryRowContext(ctx, `SELECT tokens, updated_at FROM rate_counters WHERE scope = ? AND key = ?`, l.Scope, counterKey(l)).Scan(&part, &at)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			part, at = 1, now
		case err != nil:
			return 0, fmt.Errorf("counter: %w", err)
		}
		refilled := float64(max(0, now-at)) / float64(l.Per.Milliseconds())
		left[i] = math.Min(1, part+refilled)
		one := 1 / float64(l.Times)
		if short := one - left[i]; short > 1e-9 {
			wait = max(wait, time.Duration(short*float64(l.Per)))
		}
	}
	if wait > 0 {
		return wait, nil
	}
	for i, l := range limits {
		rest := math.Max(0, left[i]-1/float64(l.Times))
		if err := run(ctx, tx, `INSERT INTO rate_counters (scope, key, tokens, updated_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (scope, key) DO UPDATE SET tokens = excluded.tokens, updated_at = excluded.updated_at`, l.Scope, counterKey(l), rest, now); err != nil {
			return 0, err
		}
	}
	return 0, run(ctx, tx, `DELETE FROM rate_counters WHERE (scope, key) IN (
		SELECT scope, key FROM rate_counters ORDER BY tokens DESC, updated_at LIMIT max(0, (SELECT count(*) FROM rate_counters) - ?))`, maxCounters)
}
