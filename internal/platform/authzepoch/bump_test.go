package authzepoch

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestRoleChangeBumpsOnlyTheWorkspaceRow(t *testing.T) {
	q := &rec{}
	if err := BumpRoles(inTx(q), q, ws); err != nil {
		t.Fatal(err)
	}
	if len(q.writes()) != 1 || !strings.Contains(q.writes()[0].sql, "VALUES") || strings.Contains(q.writes()[0].sql, "unnest") {
		t.Fatalf("a role change must touch only roles_epoch: %+v", q.calls)
	}
}

func TestGroupChangeBumpsMembersInOneAscendingDeduplicatedBatch(t *testing.T) {
	q := &rec{}
	in := ids(9, 3, 7, 3, 1, 9)
	if err := BumpSubjects(inTx(q), q, ws, in...); err != nil {
		t.Fatal(err)
	}
	if len(q.writes()) != 1 || !strings.Contains(q.writes()[0].sql, "unnest") || strings.Contains(q.writes()[0].sql, "VALUES") {
		t.Fatalf("a member change must touch only member rows, once: %+v", q.calls)
	}
	if got, want := q.writes()[0].args[1].([]uuid.UUID), ids(1, 3, 7, 9); !slices.Equal(got, want) {
		t.Fatalf("members %v, want ascending and unique %v", got, want)
	}
	if !strings.Contains(q.writes()[0].sql, "ORDER BY t.u") {
		t.Fatal("the statement must lock the member rows in ascending order itself")
	}
	if in[0] != ids(9)[0] {
		t.Fatal("the caller's slice was reordered")
	}
}

func TestWorkspaceRowBeforeMemberRowsAndBatches(t *testing.T) {
	q := &rec{}
	var many []uuid.UUID
	for i := 0; i < BatchSize+10; i++ {
		var u uuid.UUID
		j := i + 1
		u[13], u[14], u[15] = byte(j>>16), byte(j>>8), byte(j)
		many = append(many, u)
	}
	slices.Reverse(many)
	if err := Bump(inTx(q), q, ws, Change{Roles: true, Subjects: many}); err != nil {
		t.Fatal(err)
	}
	if len(q.writes()) != 3 || !strings.Contains(q.writes()[0].sql, "VALUES") {
		t.Fatalf("want the workspace row first, then two member batches: %d calls", len(q.writes()))
	}
	a, b := q.writes()[1].args[1].([]uuid.UUID), q.writes()[2].args[1].([]uuid.UUID)
	if len(a) != BatchSize || len(b) != 10 || !slices.IsSortedFunc(append(slices.Clone(a), b...), func(x, y uuid.UUID) int { return slices.Compare(x[:], y[:]) }) {
		t.Fatalf("batches %d and %d must continue one ascending order", len(a), len(b))
	}
}

func TestBumpNeedsTheTransactionOfTheWorkspace(t *testing.T) {
	q := &rec{}
	other := db.WithTxInfo(context.Background(), db.TxInfo{Workspace: uuid.New(), Q: db.QuerierOfTx(q)})
	for name, c := range map[string]struct {
		ctx  context.Context
		ws   uuid.UUID
		want error
	}{"no tx": {context.Background(), ws, ErrNoTxContext}, "other workspace": {other, ws, ErrForeignWorkspace}, "nil workspace": {inTx(q), uuid.Nil, ErrNilID}} {
		if err := BumpRoles(c.ctx, q, c.ws); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
	if err := BumpSubjects(inTx(q), q, ws, uuid.Nil); !errors.Is(err, ErrNilID) {
		t.Errorf("nil member: %v", err)
	}
	if len(q.writes()) != 0 {
		t.Fatalf("a refused bump must not reach the database: %+v", q.calls)
	}
}

func TestBumpErrorsStopTheSequence(t *testing.T) {
	boom := errors.New("boom")
	q := &rec{err: boom}
	if err := Bump(inTx(q), q, ws, Change{Roles: true, Subjects: ids(1)}); !errors.Is(err, boom) || len(q.writes()) != 1 {
		t.Fatalf("got %v after %d calls; the member rows must not be bumped after a failed workspace bump", err, len(q.writes()))
	}
}
