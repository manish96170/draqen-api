//go:build dbtest

package audit_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

var errFault = errors.New("injected read failure")

// faultDB fails the k-th statement of every transaction it runs (counted across the whole call); k = 0 only counts.
type faultDB struct {
	db.DB
	k int32
	n atomic.Int32
}

type faultTx struct {
	db.Tx
	f *faultDB
}

func (t faultTx) hit() bool { return t.f.n.Add(1) == t.f.k }

func (f *faultDB) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	return f.DB.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error { return fn(ctx, faultTx{tx, f}) })
}

func (t faultTx) Exec(ctx context.Context, sql string, a ...any) (pgconn.CommandTag, error) {
	if t.hit() {
		return pgconn.CommandTag{}, errFault
	}
	return t.Tx.Exec(ctx, sql, a...)
}

func (t faultTx) Query(ctx context.Context, sql string, a ...any) (pgx.Rows, error) {
	if t.hit() {
		return nil, errFault
	}
	return t.Tx.Query(ctx, sql, a...)
}

type errRow struct{}

func (errRow) Scan(...any) error { return errFault }

func (t faultTx) QueryRow(ctx context.Context, sql string, a ...any) pgx.Row {
	if t.hit() {
		return errRow{}
	}
	return t.Tx.QueryRow(ctx, sql, a...)
}

// A failing read or write at any statement of a seal or an anchor is an error and leaves nothing behind: not "no rows", not a partial seal, not a
// head or a pending anchor without its rows (item 30). The count of statements comes from a counting run, so the loop cannot silently shrink.
func TestEveryStatementFailureFailsClosed(t *testing.T) {
	e := sharedEnv(t)
	run := func(k int32, ws uuid.UUID) (*faultDB, error) {
		fd := &faultDB{DB: e.openDB(t), k: k}
		s, err := audit.NewSealer(fd, audit.Config{Clock: clock.System()})
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = s.SealWorkspace(context.Background(), ws)
		return fd, err
	}
	probe := uuid.New()
	e.seed(t, probe, 2, 1)
	fd, err := run(0, probe)
	if err != nil || fd.n.Load() < 6 {
		t.Fatalf("counting run: %d statements, %v", fd.n.Load(), err)
	}
	total := fd.n.Load()
	for k := int32(1); k <= total; k++ {
		ws := uuid.New()
		e.seed(t, ws, 2, 1)
		if _, err := run(k, ws); !errors.Is(err, errFault) {
			t.Fatalf("statement %d of %d: got %v", k, total, err)
		}
		if e.count(t, `SELECT count(*) FROM audit_log WHERE workspace_id=$1 AND (sealed_at IS NOT NULL OR row_hash IS NOT NULL)`, ws)+
			e.count(t, `SELECT count(*) FROM audit_chain_heads WHERE workspace_id=$1`, ws) != 0 {
			t.Fatalf("statement %d left state behind", k)
		}
	}
}

func TestAnchorStatementFailureLeavesNoHalfAnchor(t *testing.T) {
	r := newRig(t)
	count := func(k int32, ws uuid.UUID) (*faultDB, error) {
		fd := &faultDB{DB: r.e.openDB(t), k: k}
		a, err := audit.NewAnchorer(fd, audit.AnchorConfig{Config: audit.Config{Clock: r.clk}, Store: r.store, Retention: audit.MinRetention})
		if err != nil {
			t.Fatal(err)
		}
		_, err = a.AnchorWorkspace(context.Background(), ws)
		return fd, err
	}
	probe := uuid.New()
	r.seal(t, probe, 2)
	fd, err := count(0, probe)
	if err != nil || fd.n.Load() < 5 {
		t.Fatalf("counting run: %d statements, %v", fd.n.Load(), err)
	}
	for k := int32(1); k <= fd.n.Load(); k++ {
		ws := uuid.New()
		r.seal(t, ws, 2)
		if _, err := count(k, ws); !errors.Is(err, errFault) {
			t.Fatalf("statement %d: got %v", k, err)
		}
		if st := r.anchorStatus(t, ws); st != "" && st != "pending" {
			t.Fatalf("statement %d left status %q", k, st)
		}
		if _, err := count(0, ws); err != nil {
			t.Fatalf("recovery after a failure at statement %d: %v", k, err)
		}
		if st := r.anchorStatus(t, ws); st != "written" {
			t.Fatalf("recovery left %q", st)
		}
	}
}
