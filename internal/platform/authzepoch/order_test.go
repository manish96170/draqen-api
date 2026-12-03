package authzepoch

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestReadReturnsThePair(t *testing.T) {
	q := &rec{row: [2]int64{4, 9}}
	e, err := Read(inTx(q), ws, uuid.New())
	if err != nil || e.Roles != 4 || e.Subject != 9 {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := Read(context.Background(), ws, uuid.New()); !errors.Is(err, ErrNoTxContext) {
		t.Fatalf("read outside a transaction: %v", err)
	}
}

// M04: the SQL runs on the transaction of the ctx and on no other querier, by construction (there is no querier argument).
func TestStatementsRunOnTheTransactionOfTheContext(t *testing.T) {
	q, other := &rec{}, &rec{}
	ctx := db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws, Q: q})
	if err := Bump(ctx, ws, Change{Roles: true, Subjects: ids(1)}); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(ctx, ws, ids(1)[0]); err != nil {
		t.Fatal(err)
	}
	if len(q.calls) != 3 || len(other.calls) != 0 {
		t.Fatalf("calls on the transaction %d", len(q.calls))
	}
	if err := BumpRoles(db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws}), ws); !errors.Is(err, ErrNoTxContext) {
		t.Fatalf("a TxInfo without a querier: %v", err)
	}
}

// M05: once per transaction and ascending across calls.
func TestRepeatedMembersAreBumpedOncePerTransaction(t *testing.T) {
	q := &rec{}
	ctx := inTx(q)
	for _, in := range [][]uuid.UUID{ids(5), ids(5), ids(5, 7), ids(7)} {
		if err := BumpSubjects(ctx, ws, in...); err != nil {
			t.Fatal(err)
		}
	}
	var got []uuid.UUID
	for _, c := range q.calls {
		got = append(got, c.args[1].([]uuid.UUID)...)
	}
	if !slices.Equal(got, ids(5, 7)) {
		t.Fatalf("members bumped %v, want each once in ascending order", got)
	}
	if err := BumpRoles(ctx, ws); !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("workspace row after member rows: %v", err)
	}
}

func TestSeparateCallsMustStayAscending(t *testing.T) {
	q := &rec{}
	ctx := inTx(q)
	if err := BumpSubjects(ctx, ws, ids(9)...); err != nil {
		t.Fatal(err)
	}
	n := len(q.calls)
	if err := BumpSubjects(ctx, ws, ids(3)...); !errors.Is(err, ErrOutOfOrder) || len(q.calls) != n {
		t.Fatalf("a lower member after a higher one must be refused before it runs: %v (%d calls)", err, len(q.calls)-n)
	}
	if err := BumpSubjects(ctx, ws, ids(9, 12)...); err != nil {
		t.Fatalf("a higher member may follow: %v", err)
	}
	if err := BumpRoles(inTx(q), ws); err != nil || BumpRoles(inTx(q), ws) != nil {
		t.Fatalf("a fresh transaction starts empty: %v", err)
	}
}

func TestWorkspaceRowRepeatedAndFirstIsFine(t *testing.T) {
	q := &rec{}
	ctx := inTx(q)
	for i := 0; i < 3; i++ {
		if err := Bump(ctx, ws, Change{Roles: true, Subjects: ids(4)}); err != nil {
			t.Fatal(err)
		}
	}
	if len(q.calls) != 2 {
		t.Fatalf("workspace row and member once: %d statements", len(q.calls))
	}
}
