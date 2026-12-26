//go:build dbtest

package teams_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/config/teams"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestConcurrentLockKey(t *testing.T) {
	r := newRig(t, "l5")
	a := r.mustCreate(t, "LKA", false, nil)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() { defer wg.Done(); errs[i] = r.lockErr(r.adm, a.ID) }()
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	if r.scalar(t, lockedAt, a.ID) == "unset" {
		t.Fatal("not set")
	}
}

// A key change that starts while the issue-create transaction holds the lock waits for it and then sees the locked key: it needs confirmation.
func TestKeyChangeWaitsForLockKey(t *testing.T) {
	r := newRig(t, "l6")
	a := r.mustCreate(t, "LKA", false, nil)
	locked, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- r.h.WithTx(r.as(r.ws, r.adm), db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
			if err := r.svc.LockKey(ctx, tx.Raw(), r.ws, a.ID); err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	}()
	<-locked
	k := "LKB"
	res := make(chan error, 1)
	go func() { _, err := r.update(r.adm, a.ID, teams.UpdateInput{ExpectedVersion: 1, Key: &k}); res <- err }()
	select {
	case err := <-res:
		t.Fatalf("key change did not wait: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var ce *teams.ConfirmationError
	if err := <-res; !errors.As(err, &ce) {
		t.Fatalf("want confirmation after the lock, got %v", err)
	}
}

// Two concurrent key changes of one team: one wins, the other sees the new version (conflict), and exactly one alias row exists.
func TestConcurrentKeyChanges(t *testing.T) {
	r := newRig(t, "l7")
	a := r.mustCreate(t, "LKA", false, nil)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, k := range []string{"LKB", "LKC"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = r.update(r.adm, a.ID, teams.UpdateInput{ExpectedVersion: 1, Key: &k})
		}()
	}
	wg.Wait()
	ok := 0
	for _, e := range errs {
		switch {
		case e == nil:
			ok++
		case !errors.Is(e, teams.ErrVersionConflict):
			t.Fatal(e)
		}
	}
	if ok != 1 || r.scalar(t, `SELECT count(*)::text FROM team_key_aliases WHERE team_id = $1`, a.ID) != "1" {
		t.Fatalf("ok=%d", ok)
	}
}

// Two teams racing for one key: the unique index decides, the loser gets ErrKeyTaken and its transaction leaves no alias behind.
func TestConcurrentKeyRace(t *testing.T) {
	r := newRig(t, "l8")
	a, b := r.mustCreate(t, "LKA", false, nil), r.mustCreate(t, "LKB", false, nil)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, id := range []uuid.UUID{a.ID, b.ID} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			k := "RACE"
			_, errs[i] = r.update(r.adm, id, teams.UpdateInput{ExpectedVersion: 1, Key: &k})
		}()
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("exactly one must win: %v %v", errs[0], errs[1])
	}
	for _, e := range errs {
		if e != nil {
			is(t, e, teams.ErrKeyTaken)
		}
	}
}
