//go:build dbtest

package events

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func actorCtx(ws uuid.UUID) context.Context {
	return WithDeps(reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: ws, UserID: uuid.New(), MemberType: "internal", ActorType: "user"}), deps())
}

func writeOne(ctx context.Context, d db.DB, ws uuid.UUID, n int, hold time.Duration) error {
	return d.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		u := Begin(ctx, tx, UnitOpts{})
		for i := 0; i < n; i++ {
			id := newID()
			e := evt("issue.updated", id)
			e.Change = &ChangeSpec{EntityType: "Issue", Action: "update", Channels: []string{"ws"}}
			if err := u.Emit(ctx, e); err != nil {
				return err
			}
		}
		if err := u.Flush(ctx); err != nil {
			return err
		}
		if hold > 0 {
			_, err := tx.Exec(ctx, "SELECT pg_sleep($1)", hold.Seconds()) // widens the commit window for the property test only
			return err
		}
		return nil
	})
}

func TestPGRoundTrip(t *testing.T) {
	admin, dsn := startPG(t)
	d := openDB(t, dsn)
	ctx := actorCtx(ws1)
	if err := d.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		u := Begin(ctx, tx, UnitOpts{})
		for i, typ := range []string{"issue.created", "role.published", "comment.created"} {
			id := newID()
			e := evt(typ, id)
			e.IdempotencyKey = IKVersion(id, i)
			if typ == "role.published" {
				e.Audit = &AuditRow{Level: "security"}
			}
			if typ == "issue.created" {
				e.Change = &ChangeSpec{EntityType: "Issue", Action: "create"}
			}
			if err := u.Emit(ctx, e); err != nil {
				return err
			}
		}
		return u.Flush(ctx)
	}); err != nil {
		t.Fatal(err)
	}
	var n, distinct int
	var maxSeq int
	_ = admin.QueryRow(ctx, "SELECT count(*), count(DISTINCT sync_id), max(seq) FROM outbox WHERE workspace_id = $1", ws1).Scan(&n, &distinct, &maxSeq)
	var changes, audits int
	_ = admin.QueryRow(ctx, "SELECT (SELECT count(*) FROM change_log), (SELECT count(*) FROM audit_log WHERE level = 'security')").Scan(&changes, &audits)
	if n != 3 || distinct != 1 || maxSeq != 2 || changes != 1 || audits != 1 {
		t.Fatalf("outbox=%d distinct sync ids=%d max seq=%d change_log=%d audit=%d", n, distinct, maxSeq, changes, audits)
	}
}

func TestPGRollbackLeavesNothing(t *testing.T) {
	admin, dsn := startPG(t)
	d := openDB(t, dsn)
	ctx := actorCtx(ws1)
	if err := writeOne(ctx, d, ws1, 3, 0); err != nil {
		t.Fatal(err)
	}
	var n int
	// rollback: nothing remains, and the counter does not advance (no gap)
	boom := errors.New("business rule")
	err := d.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		u := Begin(ctx, tx, UnitOpts{})
		_ = u.Emit(ctx, evt("issue.created", newID()))
		if err := u.Flush(ctx); err != nil {
			return err
		}
		return boom
	})
	var last int64
	_ = admin.QueryRow(ctx, "SELECT last_sync_id FROM workspace_sync WHERE workspace_id = $1", ws1).Scan(&last)
	_ = admin.QueryRow(ctx, "SELECT count(*) FROM outbox").Scan(&n)
	if !errors.Is(err, boom) || last != 1 || n != 3 {
		t.Fatalf("rollback: err=%v last_sync_id=%d outbox=%d", err, last, n)
	}
}

func TestPGForeignWorkspaceAndDuplicateKey(t *testing.T) {
	_, dsn := startPG(t)
	d := openDB(t, dsn)
	ctx := actorCtx(ws1)
	// a Unit for a foreign workspace is refused in Go, and RLS refuses the same insert in SQL
	if err := d.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		return Begin(ctx, tx, UnitOpts{Workspace: ws2}).Emit(ctx, evt("issue.created", newID()))
	}); !errors.Is(err, ErrForeignWorkspace) {
		t.Fatalf("foreign unit: %v", err)
	}
	if err := d.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO outbox (id, workspace_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key) VALUES ($1,$2,0,'x','x',$1,'k','{}','{}','k')", newID(), ws2)
		return err
	}); err == nil {
		t.Fatal("RLS accepted a foreign-workspace outbox row")
	}
	// duplicate idempotency key: the second transaction fails as a whole
	dup := evt("issue.created", newID())
	dup.IdempotencyKey = "same-key"
	fixed := time.Now()
	put := func() error {
		return d.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			u := Begin(clockCtx(ctx, fixed), tx, UnitOpts{})
			if err := u.Emit(clockCtx(ctx, fixed), dup); err != nil {
				return err
			}
			return u.Flush(ctx)
		})
	}
	if err := put(); err != nil {
		t.Fatal(err)
	}
	if err := put(); !errors.Is(err, ErrDuplicateEvent) {
		t.Fatalf("duplicate: %v", err)
	}
}

func clockCtx(ctx context.Context, at time.Time) context.Context {
	return clock.WithContext(ctx, clock.Fake(at))
}
