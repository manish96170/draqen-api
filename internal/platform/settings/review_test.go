package settings

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// U20-02: distinct JSON documents are never equal because a number lost precision.
func TestCanonKeepsNumbersBeyondFloat64Distinct(t *testing.T) {
	pairs := [][2]string{
		{`{"v":9007199254740992}`, `{"v":9007199254740993}`},
		{`[1,[9007199254740992]]`, `[1,[9007199254740993]]`},
		{`0.1`, `0.10000000000000001`},
	}
	for _, p := range pairs {
		if string(canon(j(p[0]))) == string(canon(j(p[1]))) {
			t.Errorf("%s and %s are different values", p[0], p[1])
		}
	}
	if string(canon(j(`{"b":1,"a":2}`))) != string(canon(j(`{"a":2,"b":1}`))) {
		t.Error("key order is not a difference")
	}
}

const capReg = `[{"key":"cap.big","category":"c","value_type":"int","json_schema":{"type":"integer"},"default_value":1,"scopes":["workspace"],"instance_max":{"max":9007199254740992}}]`

// U20-03: the instance cap and the integer class are exact, not float64.
func TestInstanceCapAndIntegerClassAreExact(t *testing.T) {
	e, _ := newEngine(t, mustReg(t, capReg), nil)
	def, _ := e.reg.Def("cap.big")
	if err := e.validateValue(def, j(`9007199254740992`)); err != nil {
		t.Fatalf("the cap itself is allowed: %v", err)
	}
	if err := e.validateValue(def, j(`9007199254740993`)); err == nil || codeOf(t, err) != "instance_max" {
		t.Fatalf("one above the cap must be refused: %v", err)
	}
	if typeClassOK("int", j(`9007199254740993.5`)) || typeClassOK("int", j(`1.5`)) || !typeClassOK("int", j(`9007199254740993`)) || !typeClassOK("int", j(`1e3`)) {
		t.Fatal("integer class must be exact")
	}
	res := walk(def, []row{{scope: ScopeWorkspace, id: wsA, value: j(`9007199254740993`)}})
	if string(res.Value) != "9007199254740992" {
		t.Fatalf("clamp must land exactly on the cap: %s", res.Value)
	}
}

// U20-05: the TTL runs from the start of the load, not from its completion.
func TestExpiryStartsAtTheSnapshot(t *testing.T) {
	e, q, ctx, adv := cacheRig(t, nil)
	q.hook = func() { adv(61 * time.Second) }
	for range 2 {
		_, err := e.Resolve(ctx, q, wsA, "comments.allow_threads", Context{})
		must(t, err)
	}
	if q.count() != 2 {
		t.Fatalf("a load older than the TTL must not be cached, queries=%d", q.count())
	}
}

// U20-09: concurrent misses of one workspace and epoch share one load.
func TestConcurrentMissesShareOneLoad(t *testing.T) {
	e, q, ctx, _ := cacheRig(t, nil)
	gate := make(chan struct{})
	var once sync.Once
	q.hook = func() {
		once.Do(func() {
			for end := time.Now().Add(2 * time.Second); e.cache.waiting() < 1 && time.Now().Before(end); {
				time.Sleep(time.Millisecond)
			}
			close(gate)
		})
		<-gate
	}
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.Resolve(ctx, q, wsA, "comments.allow_threads", Context{}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if q.count() != 1 {
		t.Fatalf("queries = %d, want 1", q.count())
	}
}

// U20-08: a refused deferred scope must not reach SQL; a stub that fails any statement turns a lifted gate into an assertion failure, not a panic.
type noSQLTx struct{ db.Tx }

func (noSQLTx) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return failBatch{} }

type failBatch struct{}

func (failBatch) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, errUnexpectedSQL }
func (failBatch) Query() (pgx.Rows, error)         { return nil, errUnexpectedSQL }
func (failBatch) QueryRow() pgx.Row                { return errRow{} }
func (failBatch) Close() error                     { return nil }
func (failBatch) Tx() pgx.Tx                       { return nil }

type errRow struct{}

func (errRow) Scan(...any) error { return errUnexpectedSQL }

// A caller after Invalidate never joins a load that began before it; a waiter that is cancelled leaves without disturbing the leader.
func TestFlightsRespectInvalidationAndCancellation(t *testing.T) {
	e, q, ctx, _ := cacheRig(t, nil)
	started, release := make(chan struct{}, 4), make(chan struct{})
	q.hook = func() { started <- struct{}{}; <-release }
	run := func(c context.Context) chan error {
		out := make(chan error, 1)
		go func() { _, err := e.Resolve(c, q, wsA, "comments.allow_threads", Context{}); out <- err }()
		return out
	}
	wait := func(ch chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			close(release)
			t.Fatal("the load did not start")
		}
	}
	a := run(ctx)
	wait(started)
	cctx, cancel := context.WithCancel(ctx)
	w := run(cctx)
	for end := time.Now().Add(2 * time.Second); e.cache.waiting() < 1 && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-w; !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled waiter returns its own error: %v", err)
	}
	e.Invalidate(wsA)
	b := run(ctx)
	wait(started) // b started its own load: it did not join the flight that began before Invalidate
	close(release)
	if err := <-a; err != nil {
		t.Fatal(err)
	}
	if err := <-b; err != nil {
		t.Fatal(err)
	}
	if q.count() != 2 {
		t.Fatalf("queries = %d, want 2", q.count())
	}
}
