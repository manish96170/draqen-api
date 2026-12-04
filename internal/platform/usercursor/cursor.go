// Package usercursor is the per-user cursor of user-private state (DEC-2, data-model/02 3.1): read, unread, snooze, archive and the like change one
// counter row of one member and never allocate a sync_id, never write workspace_sync, change_log or the outbox. A sync client sees such a change through
// its own cursor (Since), the shared entities through the workspace cursor.
//
// A cursor is a version number, not a second sync channel: it carries no payload, no entity id and no ordering of changes. It only says "something private
// to you changed after the value you hold", and the client then reads its private rows (F17 notification provider). Bumps run on the transaction of
// db.TxInfo and nowhere else, so the bump commits or rolls back with the private change it belongs to (a rollback to a savepoint undoes it).
package usercursor

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var (
	// ErrNoTxContext: calls run inside WithTx or Read (the cursor belongs to a transaction); the ctx has no transaction, or q is not one (a pool, a fake).
	ErrNoTxContext = errors.New("usercursor: no transaction context (db.TxInfo)")
	// ErrForeignWorkspace: the transaction was opened for another workspace.
	ErrForeignWorkspace = errors.New("usercursor: workspace differs from the transaction's workspace")
	// ErrForeignUser: the transaction acts for another member. A cursor is private: row level security would show a read of it as "no row" (cursor 0),
	// which is a wrong answer, so the call is refused instead.
	ErrForeignUser = errors.New("usercursor: user differs from the transaction's user")
	// ErrTxMismatch: the querier is not the transaction of the ctx; the bump could commit without the private change it belongs to.
	ErrTxMismatch = errors.New("usercursor: the querier is not the transaction of the context")
	// ErrNilID: a nil workspace or user is never a cursor key.
	ErrNilID = errors.New("usercursor: nil workspace or user id")
	// ErrBadCursor: a cursor held by a client is never negative.
	ErrBadCursor = errors.New("usercursor: invalid cursor")
	// ErrCursorAhead: the client holds a cursor above the server's (a restore, a token of another life). It must resync; "unchanged" would hide changes.
	ErrCursorAhead = errors.New("usercursor: cursor is ahead of the server; resync")
)

// Bump records one private change of user in workspace ws on q, which must be the transaction of the ctx (db.TxInfo.Q) acting for ws and user, and returns
// the new cursor (the first change gives 1). It is one statement on the user's own row and takes no other lock: the row lock is the only one, so
// private changes of different users never wait for each other and never touch the workspace sync counter. A transaction that changes several private
// rows of one member bumps once; a second bump is harmless (the cursor only grows, by exactly one per call).
func Bump(ctx context.Context, q db.Querier, ws, user uuid.UUID) (int64, error) {
	tq, err := checkTx(ctx, q, ws, user)
	if err != nil {
		return 0, err
	}
	return bump(ctx, tq, ws, user)
}

// Read returns the cursor of user as the transaction q sees it right now; a member without a row has 0 ("nothing private changed yet").
func Read(ctx context.Context, q db.Querier, ws, user uuid.UUID) (int64, error) {
	tq, err := checkTx(ctx, q, ws, user)
	if err != nil {
		return 0, err
	}
	return read(ctx, tq, ws, user)
}

// Since compares the cursor a client holds with the server's: changed is true when private state moved after since. A negative since is ErrBadCursor and a
// since above the server's cursor is ErrCursorAhead (the client must resync); both return no verdict.
func Since(ctx context.Context, q db.Querier, ws, user uuid.UUID, since int64) (cur int64, changed bool, _ error) {
	tq, err := checkTx(ctx, q, ws, user)
	if err != nil {
		return 0, false, err
	}
	if since < 0 {
		return 0, false, ErrBadCursor
	}
	if cur, err = read(ctx, tq, ws, user); err != nil {
		return 0, false, err
	}
	if since > cur {
		return 0, false, ErrCursorAhead
	}
	return cur, cur > since, nil
}

// checkTx requires a real transaction of this workspace and user in the ctx (db.TxInfo, put there by WithTx after app.set_context), q to be a live
// handle of that same transaction, and returns the context's own handle: the statement runs there. A connection holds one transaction at a time, so the
// connection alone proves nothing (an ended handle shares it with the transaction that runs now). Both directions are closed: the probe on q fails for an
// ended transaction or savepoint, and the statement on the context handle fails for an ended context (pgx.ErrTxClosed, mapped to ErrTxMismatch in store.go).
// When both succeed, both handles are live on one connection, so they are the same transaction or a live savepoint of it.
func checkTx(ctx context.Context, q db.Querier, ws, user uuid.UUID) (db.Querier, error) {
	ti, ok := db.TxInfoFrom(ctx)
	switch {
	case !ok || db.TxOf(ti.Q) == nil || db.TxOf(q) == nil:
		return nil, ErrNoTxContext
	case ws == uuid.Nil || user == uuid.Nil:
		return nil, ErrNilID
	case ti.Workspace != ws:
		return nil, ErrForeignWorkspace
	case ti.User != user:
		return nil, ErrForeignUser
	case !db.SameTx(ti.Q, q):
		return nil, ErrTxMismatch
	}
	if err := live(ctx, q); err != nil {
		return nil, err
	}
	return ti.Q, nil
}
