package authzepoch

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestReadReturnsThePair(t *testing.T) {
	q := &rec{row: [2]int64{4, 9}}
	e, err := Read(inTx(q), q, ws, uuid.New())
	if err != nil || e.Roles != 4 || e.Subject != 9 {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := Read(context.Background(), q, ws, uuid.New()); !errors.Is(err, ErrNoTxContext) {
		t.Fatalf("read outside a transaction: %v", err)
	}
}

// R2-M02: the querier of the ctx must be a transaction; a pool or a fake querier would autocommit the bump and survive the rollback of the transaction.
type pool struct{ db.Querier }

func TestOnlyATransactionIsAccepted(t *testing.T) {
	q := &rec{}
	ctx := db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws, Q: pool{q}})
	if err := BumpRoles(ctx, pool{q}, ws); !errors.Is(err, ErrNoTxContext) {
		t.Fatalf("bump on a pool: %v", err)
	}
	if _, err := Read(ctx, pool{q}, ws, uuid.New()); !errors.Is(err, ErrNoTxContext) {
		t.Fatalf("read on a pool: %v", err)
	}
	if err := BumpRoles(db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws}), q, ws); !errors.Is(err, ErrNoTxContext) {
		t.Fatalf("a TxInfo without a querier: %v", err)
	}
	if len(q.calls) != 0 {
		t.Fatalf("a refused call reached the database: %d", len(q.calls))
	}
}

// The SQL runs on the transaction of the ctx and on no other querier, by construction (there is no querier argument).
func TestStatementsRunOnTheTransactionOfTheContext(t *testing.T) {
	q, other := &rec{}, &rec{}
	if err := Bump(inTx(q), q, ws, Change{Roles: true, Subjects: ids(1)}); err != nil {
		t.Fatal(err)
	}
	if len(q.writes()) != 2 || len(other.calls) != 0 {
		t.Fatalf("writes on the transaction %d, on another %d", len(q.writes()), len(other.calls))
	}
}

// M05: once per transaction (the database skips a raised row) and ascending across calls.
func TestRepeatedMembersAreRaisedOncePerTransaction(t *testing.T) {
	q := &rec{}
	ctx := inTx(q)
	for _, in := range [][]uuid.UUID{ids(5), ids(5), ids(5, 7), ids(7)} {
		if err := BumpSubjects(ctx, q, ws, in...); err != nil {
			t.Fatal(err)
		}
	}
	var got []uuid.UUID
	for _, c := range q.writes() {
		got = append(got, c.args[1].([]uuid.UUID)...)
	}
	if !slices.Equal(got, ids(5, 7)) {
		t.Fatalf("members written %v, want each once in ascending order", got)
	}
	if err := BumpRoles(ctx, q, ws); !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("workspace row after member rows: %v", err)
	}
}

func TestSeparateCallsMustStayAscending(t *testing.T) {
	q := &rec{}
	ctx := inTx(q)
	if err := BumpSubjects(ctx, q, ws, ids(9)...); err != nil {
		t.Fatal(err)
	}
	n := len(q.writes())
	if err := BumpSubjects(ctx, q, ws, ids(3)...); !errors.Is(err, ErrOutOfOrder) || len(q.writes()) != n {
		t.Fatalf("a lower member after a higher one must be refused before it runs: %v", err)
	}
	if err := BumpSubjects(ctx, q, ws, ids(9, 12)...); err != nil {
		t.Fatalf("a higher member may follow: %v", err)
	}
	fresh := &rec{}
	if err := BumpRoles(inTx(fresh), fresh, ws); err != nil {
		t.Fatalf("a fresh transaction starts empty: %v", err)
	}
}

func TestWorkspaceRowRepeatedAndFirstIsFine(t *testing.T) {
	q := &rec{}
	ctx := inTx(q)
	for i := 0; i < 3; i++ {
		if err := Bump(ctx, q, ws, Change{Roles: true, Subjects: ids(4)}); err != nil {
			t.Fatal(err)
		}
	}
	if len(q.writes()) != 2 {
		t.Fatalf("workspace row and member once: %d statements", len(q.writes()))
	}
}

// R2-B01: what a transaction raised is read from the rows, so a rollback to a savepoint (the rows go back) lets the bump run again.
func TestBumpRunsAgainAfterASavepointRollback(t *testing.T) {
	q := &rec{}
	ctx := inTx(q)
	ch := Change{Roles: true, Subjects: ids(4, 6)}
	if err := Bump(ctx, q, ws, ch); err != nil {
		t.Fatal(err)
	}
	q.savepointRollback()
	if err := Bump(ctx, q, ws, ch); err != nil {
		t.Fatalf("after the rollback of the savepoint: %v", err)
	}
	if len(q.writes()) != 4 {
		t.Fatalf("%d write statements, want the bump twice (workspace row and members each time)", len(q.writes()))
	}
}

var _ pgx.Tx = (*rec)(nil)
