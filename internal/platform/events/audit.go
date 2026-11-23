package events

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// auditSQL calls audit.write (data-model 06 12.2: SECURITY DEFINER, workspace from the GUC, inserts the unsealed row). The argument list is
// not fixed by the spec (the skeleton is U06's): action, level, outcome, target type, target id, metadata. Owner question.
const auditSQL = "SELECT audit.write($1, $2, $3, $4, $5, $6::jsonb)"

// AuditOnly writes an audit row without a sync_id (denied checks, reads); ErrSealed after Seal.
func (u *Unit) AuditOnly(ctx context.Context, a AuditRow) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.sealed {
		return ErrSealed
	}
	if u.bindLocked(ctx); u.err != nil {
		return u.err
	}
	if u.deps.Catalogue == nil {
		return ErrNoCatalogue
	}
	if _, ok := u.deps.Catalogue(a.Action); !ok {
		return fmt.Errorf("%w: audit action %q", ErrUnknownType, a.Action)
	}
	return u.writeAudit(ctx, a)
}

// writeAudit validates and writes one row at once (lock-order step 6: before any allocation). A failure dooms the transaction.
func (u *Unit) writeAudit(ctx context.Context, a AuditRow) error {
	if a.Action == "" || a.Level != "" && !levelSet[a.Level] || a.Outcome != "" && !outcomeSet[a.Outcome] {
		return bad("audit row needs an action, level log|security and outcome success|denied|failure")
	}
	if a.Level == "" {
		a.Level = "log"
	}
	if a.Outcome == "" {
		a.Outcome = "success"
	}
	meta := make(map[string]any, len(a.Details)+1)
	for k, v := range a.Details {
		meta[k] = v
	}
	if _, ok := meta["v"]; !ok {
		meta["v"] = 1
	}
	raw, err := encode(meta)
	if err != nil {
		return bad("audit details cannot be marshalled")
	}
	var target any
	if a.Target.ID != ([16]byte{}) {
		target = a.Target.ID
	}
	b := &pgx.Batch{}
	b.Queue(auditSQL, a.Action, a.Level, a.Outcome, nullStr(a.Target.Type), target, string(raw))
	if err := u.exec(ctx, b); err != nil {
		u.err = failure("audit.write", err)
		return u.err
	}
	return nil
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// exec sends the batch and reads every result so a failing statement surfaces here and not at commit.
func (u *Unit) exec(ctx context.Context, b *pgx.Batch) error {
	br := u.tx.SendBatch(ctx, b)
	var first error
	for range b.QueuedQueries {
		if _, err := br.Exec(); err != nil && first == nil {
			first = err
		}
	}
	if err := br.Close(); err != nil && first == nil {
		first = err
	}
	return first
}

// ErrDuplicateEvent: the outbox unique key (workspace, idempotency key) already exists, a retried producer (events.md 1.5).
var ErrDuplicateEvent = errors.New("events: duplicate idempotency key")

// dbFailure keeps the cause for errors.Is and As but prints only the operation and SQLSTATE: the text of a database error can carry
// values (keys, constraint details), so it never reaches logs through this error (self-check item 11).
type dbFailure struct {
	op    string
	state string
	cause error
}

func (e *dbFailure) Error() string {
	if e.state == "" {
		return "events: " + e.op + " failed"
	}
	return "events: " + e.op + " failed (sqlstate " + e.state + ")"
}
func (e *dbFailure) Unwrap() error { return e.cause }
func (e *dbFailure) Is(t error) bool {
	return t == ErrDuplicateEvent && e.state == "23505"
}

func failure(op string, err error) error {
	state := "-"
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		state = pe.Code
	}
	return &dbFailure{op, state, err}
}
