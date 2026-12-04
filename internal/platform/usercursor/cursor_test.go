package usercursor

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type savepoint struct{ *rec }

type opaque struct{ db.Querier }

// Every call needs the transaction of the context, for this workspace and this user; a refused call reaches no database.
func TestRefusesAnythingButTheOwnTransaction(t *testing.T) {
	q, other := &rec{}, &rec{}
	ctx := inTx(q)
	otherUser, otherWs := uuid.New(), uuid.New()
	cases := []struct {
		name string
		ctx  context.Context
		q    db.Querier
		ws   uuid.UUID
		u    uuid.UUID
		want error
	}{
		{"no transaction context", context.Background(), q, ws, user, ErrNoTxContext},
		{"another workspace", ctx, q, otherWs, user, ErrForeignWorkspace},
		{"another user", ctx, q, ws, otherUser, ErrForeignUser},
		{"nil workspace", ctx, q, uuid.Nil, user, ErrNilID},
		{"nil user", ctx, q, ws, uuid.Nil, ErrNilID},
		{"another transaction", ctx, other, ws, user, ErrTxMismatch},
		{"a handle that hides the transaction", ctx, opaque{q}, ws, user, ErrNoTxContext},
	}
	for _, c := range cases {
		if _, err := Bump(c.ctx, c.q, c.ws, c.u); !errors.Is(err, c.want) {
			t.Errorf("Bump, %s: %v, want %v", c.name, err, c.want)
		}
		if _, err := Read(c.ctx, c.q, c.ws, c.u); !errors.Is(err, c.want) {
			t.Errorf("Read, %s: %v, want %v", c.name, err, c.want)
		}
		if _, _, err := Since(c.ctx, c.q, c.ws, c.u, 0); !errors.Is(err, c.want) {
			t.Errorf("Since, %s: %v, want %v", c.name, err, c.want)
		}
	}
	if n := len(q.calls) + len(other.calls); n != 0 {
		t.Fatalf("a refused call reached a database: %d statements", n)
	}
	if n, err := Bump(ctx, savepoint{q}, ws, user); err != nil || n != 1 {
		t.Fatalf("a savepoint handle of the transaction: %d, %v", n, err)
	}
}

// A bump is one statement on user_cursors and nothing else: no sync_id, no change_log, no workspace row (a cursor is not a second sync channel).
func TestBumpTouchesOnlyTheUserCursor(t *testing.T) {
	q := &rec{}
	for i := int64(1); i <= 3; i++ {
		if n, err := Bump(inTx(q), q, ws, user); err != nil || n != i {
			t.Fatalf("bump %d: %d, %v", i, n, err)
		}
	}
	if len(q.calls) != 3 {
		t.Fatalf("%d statements for 3 bumps", len(q.calls))
	}
	for _, c := range q.calls {
		low := strings.ToLower(c.sql)
		if !strings.Contains(low, "user_cursors") {
			t.Errorf("a statement that is not on user_cursors: %s", c.sql)
		}
		for _, bad := range []string{"sync_id", "next_sync", "workspace_sync", "change_log", "outbox", "audit"} {
			if strings.Contains(low, bad) {
				t.Errorf("a cursor statement mentions %q: %s", bad, c.sql)
			}
		}
		if c.args[0] != ws || c.args[1] != user {
			t.Errorf("the statement is not keyed by (workspace, user): %v", c.args)
		}
	}
}

func TestReadMissingRowIsZero(t *testing.T) {
	q := &rec{}
	if n, err := Read(inTx(q), q, ws, user); err != nil || n != 0 {
		t.Fatalf("no row: %d, %v", n, err)
	}
	q.seq = 7
	if n, err := Read(inTx(q), q, ws, user); err != nil || n != 7 {
		t.Fatalf("row 7: %d, %v", n, err)
	}
	q.err = errors.New("boom")
	if _, err := Read(inTx(q), q, ws, user); err == nil {
		t.Fatal("a database error was swallowed")
	}
}

// Since: a client holding the cursor learns whether its private state changed. A cursor ahead of the server (a restore, a token of another life) or
// below zero is an error that forces a resync, never "unchanged".
func TestSinceSeesChangesThroughItsOwnCursor(t *testing.T) {
	q := &rec{seq: 5}
	ctx := inTx(q)
	cases := []struct {
		since   int64
		cur     int64
		changed bool
		err     error
	}{{5, 5, false, nil}, {4, 5, true, nil}, {0, 5, true, nil}, {6, 0, false, ErrCursorAhead}, {-1, 0, false, ErrBadCursor}}
	for _, c := range cases {
		cur, changed, err := Since(ctx, q, ws, user, c.since)
		if cur != c.cur || changed != c.changed || !errors.Is(err, c.err) {
			t.Errorf("since %d: (%d, %v, %v), want (%d, %v, %v)", c.since, cur, changed, err, c.cur, c.changed, c.err)
		}
	}
	empty := &rec{}
	if cur, changed, err := Since(inTx(empty), empty, ws, user, 0); err != nil || cur != 0 || changed {
		t.Fatalf("a user without a cursor row: (%d, %v, %v)", cur, changed, err)
	}
}

// U65-1: a transaction context whose transaction ended is stale even when a new transaction runs on the same connection. The connection alone does not
// identify a transaction, so a call whose context transaction is closed is refused and reaches no statement of the new transaction.
func TestStaleTransactionContextOnAReusedConnection(t *testing.T) {
	old := &rec{}
	ctx := inTx(old)
	old.closed = true
	fresh := &rec{conn: old.Conn()}
	if n, err := Bump(ctx, fresh, ws, user); !errors.Is(err, ErrTxMismatch) || n != 0 {
		t.Fatalf("Bump: %d, %v, want ErrTxMismatch", n, err)
	}
	if _, err := Read(ctx, fresh, ws, user); !errors.Is(err, ErrTxMismatch) {
		t.Fatalf("Read: %v, want ErrTxMismatch", err)
	}
	if _, _, err := Since(ctx, fresh, ws, user, 0); !errors.Is(err, ErrTxMismatch) {
		t.Fatalf("Since: %v, want ErrTxMismatch", err)
	}
	if len(fresh.calls) != 0 {
		t.Fatalf("a stale context reached the new transaction: %d statements", len(fresh.calls))
	}
}
