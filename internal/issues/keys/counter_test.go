package keys

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestAllocateUsesCallerTransaction(t *testing.T) {
	ws, team := uuid.New(), uuid.New()
	tx := newFakeTx()
	ctx := txContext(tx, ws)
	var gotTx db.Tx
	lock := func(_ context.Context, supplied db.Tx, w, id uuid.UUID) error {
		gotTx = supplied
		if w != ws || id != team {
			t.Fatal("wrong team or workspace")
		}
		tx.stagedLock = true
		return nil
	}
	first, err := Allocate(ctx, tx, ws, team, 3, lock)
	if err != nil || first != 1 || gotTx != tx || len(tx.statements) != 2 {
		t.Fatalf("first=%d err=%v statements=%v", first, err, tx.statements)
	}
	if tx.statements[0] != insertCounter || tx.statements[1] != advanceCounter || tx.args[1][2] != int64(3) {
		t.Fatal("counter statements or range changed")
	}
	if tx.persisted || tx.commit(ctx) != nil || !tx.persisted {
		t.Fatal("effects must wait for caller commit")
	}
}

func TestAllocateRejectsMissingOrFailedLock(t *testing.T) {
	ws, team := uuid.New(), uuid.New()
	for _, fail := range []bool{false, true} {
		tx := newFakeTx()
		var lock TeamLocker
		if fail {
			lock = func(context.Context, db.Tx, uuid.UUID, uuid.UUID) error {
				tx.stagedLock = true
				return errors.New("provider failed")
			}
		}
		ctx := txContext(tx, ws)
		if _, err := Allocate(ctx, tx, ws, team, 1, lock); !errors.Is(err, ErrTeamLock) {
			t.Fatalf("fail=%v: %v", fail, err)
		}
		if len(tx.statements) != 0 || !errors.Is(tx.commit(ctx), ErrTeamLock) || tx.persisted {
			t.Fatal("failed lock must not allocate or commit")
		}
	}
}

func TestAllocateFailurePoisonsCommit(t *testing.T) {
	ws, team := uuid.New(), uuid.New()
	for _, scan := range []bool{false, true} {
		tx := newFakeTx()
		cause := errors.New("private database details")
		if scan {
			tx.scanErr = cause
		} else {
			tx.execErr = cause
		}
		ctx := txContext(tx, ws)
		lock := func(context.Context, db.Tx, uuid.UUID, uuid.UUID) error { tx.stagedLock = true; return nil }
		if _, err := Allocate(ctx, tx, ws, team, 1, lock); !errors.Is(err, ErrAllocation) || !errors.Is(err, cause) || strings.Contains(err.Error(), cause.Error()) {
			t.Fatalf("scan=%v: %v", scan, err)
		}
		if !errors.Is(tx.commit(ctx), ErrAllocation) || tx.persisted {
			t.Fatal("failed allocation must not commit a key lock")
		}
	}
}

func TestAllocateRejectsWrongTransactionAndWorkspace(t *testing.T) {
	ws, other, team := uuid.New(), uuid.New(), uuid.New()
	tx, another := newFakeTx(), newFakeTx()
	lock := func(context.Context, db.Tx, uuid.UUID, uuid.UUID) error { t.Fatal("lock called"); return nil }
	for _, tc := range []struct {
		ctx context.Context
		tx  db.Tx
		ws  uuid.UUID
		n   int64
	}{
		{context.Background(), tx, ws, 1},
		{txContext(another, ws), tx, ws, 1},
		{txContext(tx, other), tx, ws, 1},
		{txContext(tx, ws), tx, ws, 0},
		{txContext(tx, ws), (*fakeTx)(nil), ws, 1},
	} {
		if _, err := Allocate(tc.ctx, tc.tx, tc.ws, team, tc.n, lock); !errors.Is(err, ErrCounterInput) {
			t.Fatalf("unexpected error: %v", err)
		}
	}
}
