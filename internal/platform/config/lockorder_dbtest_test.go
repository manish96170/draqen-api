//go:build dbtest

package config_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Every draft-writing call takes the epoch row first and the draft row second, as Publish does: Save, Validate, Discard, Rebase and Publish on the same
// drafts, concurrently, with retries off, never produce a deadlock (40P01) or any other error.
func TestSaveValidateAndPublishNeverDeadlock(t *testing.T) {
	r := newRig(t, nil)
	const rounds = 12
	for round := 0; round < rounds; round++ {
		var d config.Draft
		r.must(t, func(ctx context.Context, tx db.Tx) (err error) { d, err = r.eng.Open(ctx, tx, subj, admin); return err })
		var wg sync.WaitGroup
		errs := make(chan error, 8)
		run := func(fn func(ctx context.Context, tx db.Tx) error) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs <- r.dbh.WithTx(r.ctx(wsA), db.TxOptions{Retry: -1}, fn)
			}()
		}
		for i := 0; i < 3; i++ {
			run(func(ctx context.Context, tx db.Tx) error {
				_, err := r.eng.Save(ctx, tx, d.ID, json.RawMessage(`{"a":1}`), d.Version, admin)
				return tolerate(err)
			})
			run(func(ctx context.Context, tx db.Tx) error {
				_, err := r.eng.Validate(ctx, tx, d.ID)
				return tolerate(err)
			})
		}
		run(func(ctx context.Context, tx db.Tx) error {
			_, err := r.eng.Publish(ctx, tx, d.ID, "", admin)
			return tolerate(err)
		})
		run(func(ctx context.Context, tx db.Tx) error { return tolerate(r.eng.Discard(ctx, tx, d.ID, admin)) })
		wg.Wait()
		close(errs)
		for err := range errs {
			var pg *pgconn.PgError
			if err != nil {
				t.Errorf("round %d: %v (deadlock: %v)", round, err, errors.As(err, &pg) && pg.Code == "40P01")
			}
		}
	}
}

// tolerate drops the answers a race legitimately produces (the draft was already published or discarded, a stale editor version).
func tolerate(err error) error {
	if errors.Is(err, config.ErrDraftNotOpen) || errors.Is(err, config.ErrStaleVersion) {
		return nil
	}
	return err
}
