package authzepoch

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type call struct {
	sql  string
	args []any
}

type rec struct {
	db.Querier
	calls []call
	err   error
	row   [2]int64
}

type results struct {
	pgx.BatchResults
	r *rec
}

func (x results) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, x.r.err }
func (x results) QueryRow() pgx.Row                { return fakeRow{x.r.row} }
func (x results) Close() error                     { return nil }

func (r *rec) SendBatch(_ context.Context, b *pgx.Batch) pgx.BatchResults {
	for _, q := range b.QueuedQueries {
		r.calls = append(r.calls, call{q.SQL, q.Arguments})
	}
	return results{r: r}
}

type fakeRow struct{ v [2]int64 }

func (f fakeRow) Scan(dst ...any) error {
	*dst[0].(*int64), *dst[1].(*int64) = f.v[0], f.v[1]
	return nil
}

var ws = uuid.MustParse("00000000-0000-0000-0000-0000000000a1")

func inTx(q db.Querier) context.Context {
	return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws, Q: q})
}

func ids(n ...byte) []uuid.UUID {
	out := make([]uuid.UUID, len(n))
	for i, b := range n {
		out[i][15] = b
	}
	return out
}

func TestRoleChangeBumpsOnlyTheWorkspaceRow(t *testing.T) {
	q := &rec{}
	if err := BumpRoles(inTx(q), q, ws); err != nil {
		t.Fatal(err)
	}
	if len(q.calls) != 1 || !strings.Contains(q.calls[0].sql, "authz_roles_epochs") || strings.Contains(q.calls[0].sql, "authz_subject_epochs") {
		t.Fatalf("a role change must touch only roles_epoch: %+v", q.calls)
	}
}

func TestGroupChangeBumpsMembersInOneAscendingDeduplicatedBatch(t *testing.T) {
	q := &rec{}
	in := ids(9, 3, 7, 3, 1, 9)
	if err := BumpSubjects(inTx(q), q, ws, in...); err != nil {
		t.Fatal(err)
	}
	if len(q.calls) != 1 || !strings.Contains(q.calls[0].sql, "authz_subject_epochs") || strings.Contains(q.calls[0].sql, "authz_roles_epochs") {
		t.Fatalf("a member change must touch only member rows, once: %+v", q.calls)
	}
	if got, want := q.calls[0].args[1].([]uuid.UUID), ids(1, 3, 7, 9); !slices.Equal(got, want) {
		t.Fatalf("members %v, want ascending and unique %v", got, want)
	}
	if !strings.Contains(q.calls[0].sql, "ORDER BY t.u") {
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
	if len(q.calls) != 3 || !strings.Contains(q.calls[0].sql, "authz_roles_epochs") {
		t.Fatalf("want the workspace row first, then two member batches: %d calls", len(q.calls))
	}
	a, b := q.calls[1].args[1].([]uuid.UUID), q.calls[2].args[1].([]uuid.UUID)
	if len(a) != BatchSize || len(b) != 10 || !slices.IsSortedFunc(append(slices.Clone(a), b...), func(x, y uuid.UUID) int { return slices.Compare(x[:], y[:]) }) {
		t.Fatalf("batches %d and %d must continue one ascending order", len(a), len(b))
	}
}

func TestBumpNeedsTheTransactionOfTheWorkspace(t *testing.T) {
	q := &rec{}
	other := db.WithTxInfo(context.Background(), db.TxInfo{Workspace: uuid.New(), Q: q})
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
	if len(q.calls) != 0 {
		t.Fatalf("a refused bump must not reach the database: %+v", q.calls)
	}
}

func TestBumpErrorsStopTheSequence(t *testing.T) {
	boom := errors.New("boom")
	q := &rec{err: boom}
	if err := Bump(inTx(q), q, ws, Change{Roles: true, Subjects: ids(1)}); !errors.Is(err, boom) || len(q.calls) != 1 {
		t.Fatalf("got %v after %d calls; the member rows must not be bumped after a failed workspace bump", err, len(q.calls))
	}
}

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
