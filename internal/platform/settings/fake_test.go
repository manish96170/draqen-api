package settings

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

var (
	wsA  = uuid.MustParse("0000000a-0000-4000-8000-00000000000a")
	wsB  = uuid.MustParse("0000000b-0000-4000-8000-00000000000b")
	t0   = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	team = uuid.MustParse("00000001-0000-4000-8000-000000000001")
	usr  = uuid.MustParse("00000002-0000-4000-8000-000000000002")
)

// fakeQ answers the two load statements from a row set and counts every statement; nothing else is understood.
type fakeQ struct {
	db.Querier
	mu    sync.Mutex
	rows  map[uuid.UUID][]fakeRow
	calls []string
	hook  func()
	iso   string // transaction isolation the fake reports (default read committed)
}

type fakeRow struct {
	scope  string
	id     uuid.UUID
	key    Key
	value  string
	locked bool
}

func (f *fakeQ) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	f.mu.Lock()
	f.calls = append(f.calls, sql)
	var out []fakeRow
	for _, r := range f.rows[args[0].(uuid.UUID)] {
		user := r.scope == ScopeUser
		if strings.Contains(sql, "<> 'user'") && !user || strings.Contains(sql, "= 'user'") && user && r.id == args[1].(uuid.UUID) {
			out = append(out, r)
		}
	}
	h := f.hook
	f.mu.Unlock()
	if h != nil {
		h()
	}
	iso := f.iso
	if iso == "" {
		iso = readCommitted
	}
	return &fakeRows{rows: out, i: -1, iso: iso}, nil
}

// SendBatch serves the one-statement batches of queryRows: the statement goes through Query, so the counting and the row set stay in one place.
func (f *fakeQ) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	return &fakeBatch{f: f, ctx: ctx, q: b.QueuedQueries[0]}
}

type fakeBatch struct {
	f   *fakeQ
	ctx context.Context
	q   *pgx.QueuedQuery
}

func (b *fakeBatch) Query() (pgx.Rows, error)         { return b.f.Query(b.ctx, b.q.SQL, b.q.Arguments...) }
func (b *fakeBatch) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, nil }
func (b *fakeBatch) QueryRow() pgx.Row                { return nil }
func (b *fakeBatch) Close() error                     { return nil }
func (b *fakeBatch) Tx() pgx.Tx                       { return nil }

func (f *fakeQ) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.calls) }

type fakeRows struct {
	rows []fakeRow
	i    int
	iso  string
}

func (r *fakeRows) Next() bool { r.i++; return r.i <= len(r.rows) } // the last row is the sentinel
func (r *fakeRows) Scan(d ...any) error {
	*d[5].(*string) = r.iso
	if r.i == len(r.rows) {
		*d[0].(**string), *d[1].(**uuid.UUID), *d[2].(**string), *d[4].(**bool) = nil, nil, nil, nil
		return nil
	}
	x := r.rows[r.i]
	k, b := string(x.key), x.locked
	*d[0].(**string), *d[1].(**uuid.UUID), *d[2].(**string), *d[3].(*json.RawMessage), *d[4].(**bool) = &x.scope, &x.id, &k, json.RawMessage(x.value), &b
	return nil
}
func (r *fakeRows) Close()                                       {}
func (r *fakeRows) Err() error                                   { return nil }
func (r *fakeRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *fakeRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *fakeRows) Values() ([]any, error)                       { return nil, nil }
func (r *fakeRows) RawValues() [][]byte                          { return nil }
func (r *fakeRows) TypeMap() *pgtype.Map                         { return nil }
func (r *fakeRows) Conn() *pgx.Conn                              { return nil }

// ctxFor is a read-only simulated transaction of ws; writes=true makes it a writing one (never cacheable).
func ctxFor(ws uuid.UUID, q db.Querier, writes bool) context.Context {
	return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws, Q: q, Writes: writes, Simulated: true})
}

func mustReg(t testing.TB, js string) Registry {
	t.Helper()
	es, err := decodeFile([]byte(js))
	if err != nil {
		t.Fatal(err)
	}
	r, err := fromEntries(es)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func newEngine(t testing.TB, r Registry, mod func(*Deps)) (*Engine, *clock.FakeClock) {
	t.Helper()
	clk := clock.Fake(t0)
	d := Deps{Registry: r, Clock: clk}
	if mod != nil {
		mod(&d)
	}
	e, err := New(d)
	if err != nil {
		t.Fatal(err)
	}
	return e, clk
}

func j(s string) json.RawMessage { return json.RawMessage(s) }

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newClock() clock.Clock { return clock.Fake(t0) }

var errUnexpectedSQL = errors.New("unexpected SQL")

func fileOf(t testing.TB, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func ex0(t testing.TB) string       { return fileOf(t, "example.json") }
func deferred0(t testing.TB) string { return fileOf(t, "deferred_shell_layout.json") }
