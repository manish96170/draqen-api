// Package authzepoch writes and reads the segmented authorization epochs of DEC-2 (data-model/01 3.1.2): roles_epoch (one row per workspace, shared
// by many subjects) and authz_epoch (one row per member). app.set_context returns the pair of the transaction's workspace and user in the same round
// trip; the authorization caches are keyed by that pair, so a bump committed with an access change is seen by the next transaction that starts.
//
// Bumps are lock-order step 7 (data-model/02 3.1): after the domain rows and audit.write, before ops.next_sync_id, the workspace row first and the member
// rows after it, ascending by user. They run on the transaction of db.TxInfo and nowhere else, so the bump commits or rolls back with the access change.
// A transaction that can write never uses the shared authorization caches (TxInfo.Writes): what it loads may be uncommitted.
package authzepoch

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var (
	// ErrNoTxContext: bumps and reads run inside WithTx (the epoch belongs to a transaction); there is no transaction in the ctx.
	ErrNoTxContext = errors.New("authzepoch: no transaction context (db.TxInfo)")
	// ErrForeignWorkspace: the transaction was opened for another workspace.
	ErrForeignWorkspace = errors.New("authzepoch: workspace differs from the transaction's workspace")
	// ErrNilID: a nil workspace or member id is never an epoch key (the nil subject is the workspace row).
	ErrNilID = errors.New("authzepoch: nil workspace or user id")
	// ErrOutOfOrder: a later call would lock a member row below one this transaction already locked, or the workspace row after member rows. Two
	// transactions doing that in opposite orders can deadlock: collect every affected member and call once.
	ErrOutOfOrder = errors.New("authzepoch: bump out of lock order in this transaction; bump the workspace first and every member in one ascending call")
)

// Change says which epochs one access-changing transaction bumps. Roles covers what many subjects share (roles, role permissions, group definitions,
// the workspace security policy, team structure); Subjects are the members whose own access changed (assignments, group membership, team
// membership, elevations, shares, member role, status, type). A role change sets only Roles; a group membership change sets only Subjects.
type Change struct {
	Roles    bool
	Subjects []uuid.UUID
}

// BatchSize is the number of member rows one statement bumps; larger sets run as several statements in the same ascending order.
const BatchSize = 5000

// The workspace row (roles_epoch) is the row of the nil subject; member rows have the member's user id (data-model 01 3.1.2, migration 20260101000610).
const rolesSQL = `INSERT INTO authz_epochs (workspace_id, subject_id) VALUES ($1::uuid, '00000000-0000-0000-0000-000000000000'::uuid)
 ON CONFLICT (workspace_id, subject_id) DO UPDATE SET authz_epoch = authz_epochs.authz_epoch + 1`

const subjectsSQL = `INSERT INTO authz_epochs (workspace_id, subject_id) SELECT $1::uuid, t.u FROM unnest($2::uuid[]) AS t(u) ORDER BY t.u
 ON CONFLICT (workspace_id, subject_id) DO UPDATE SET authz_epoch = authz_epochs.authz_epoch + 1`

// Bump applies c on the transaction of the ctx (db.TxInfo.Q, never another querier): the workspace row first, then the member rows in ascending order.
// Each row is bumped once per transaction: a row already bumped is skipped, and a call that would lock out of order is refused (ErrOutOfOrder) before
// it runs anything. A member without a row gets one (epoch 1; a missing row reads as 0, "not loaded", which no cache stores). An empty Change does nothing.
func Bump(ctx context.Context, ws uuid.UUID, c Change) error {
	ti, err := txOf(ctx, ws)
	if err != nil {
		return err
	}
	users := slices.Clone(c.Subjects)
	slices.SortFunc(users, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	users = slices.Compact(users)
	if slices.Contains(users, uuid.Nil) {
		return ErrNilID
	}
	st := stateOf(ti)
	st.mu.Lock()
	defer st.mu.Unlock()
	users, err = st.plan(c.Roles, users)
	if err != nil {
		return err
	}
	if c.Roles && !st.roles {
		if err := exec(ctx, ti.Q, rolesSQL, ws); err != nil {
			return err
		}
		st.roles = true
	}
	for len(users) > 0 {
		n := min(BatchSize, len(users))
		if err := exec(ctx, ti.Q, subjectsSQL, ws, users[:n]); err != nil {
			return err
		}
		st.done(users[:n])
		users = users[n:]
	}
	return nil
}

// BumpRoles is Bump(ctx, ws, Change{Roles: true}): a role, permission or group-definition change touches no member row.
func BumpRoles(ctx context.Context, ws uuid.UUID) error { return Bump(ctx, ws, Change{Roles: true}) }

// BumpSubjects is Bump(ctx, ws, Change{Subjects: users}).
func BumpSubjects(ctx context.Context, ws uuid.UUID, users ...uuid.UUID) error {
	return Bump(ctx, ws, Change{Subjects: users})
}

// txOf requires a transaction of this workspace in the ctx (db.TxInfo, put there by WithTx after app.set_context).
func txOf(ctx context.Context, ws uuid.UUID) (db.TxInfo, error) {
	ti, ok := db.TxInfoFrom(ctx)
	switch {
	case !ok || ti.Q == nil:
		return ti, ErrNoTxContext
	case ws == uuid.Nil:
		return ti, ErrNilID
	case ti.Workspace != ws:
		return ti, ErrForeignWorkspace
	}
	return ti, nil
}

// exec runs one statement as a one-statement batch, the sanctioned SQL sink of platform code (rawsqllint).
func exec(ctx context.Context, q db.Querier, sql string, args ...any) error {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	br := q.SendBatch(ctx, b)
	_, err := br.Exec()
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	return err
}
