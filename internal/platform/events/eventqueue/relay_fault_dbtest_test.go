//go:build dbtest

package eventqueue_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/events/eventqueue"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// An error injected into each read of the relay publishes nothing and is returned: never "queue empty" and never "no lag".
func TestReadErrorsNeverLookEmpty(t *testing.T) {
	e := startPG(t)
	seed(t, e.admin, uuid.New(), 1, 3, "events-rules")
	seed(t, e.admin, uuid.Nil, 1, 1, "events-config")
	// a failed read relays nothing of its scope; the unrelayed rows that must remain (the instance scope has its own pass, so it may succeed)
	for on, left := range map[string]int{"GROUP BY workspace_id": 4, "outbox_relay_state WHERE": 4, "pg_try_advisory_xact_lock": 4,
		"ORDER BY sync_id, seq, created_at LIMIT": 4} {
		p, m := &recPub{}, &metrics{}
		f := newFault(e.open(t), on)
		r := newRelayDB(t, f, p, m)
		_, err := r.Sweep(context.Background(), 0)
		if err == nil || f.hits.Load() == 0 {
			t.Fatalf("%s: hits %d, err %v", on, f.hits.Load(), err)
		}
		if strings.Contains(err.Error(), marker) {
			t.Fatalf("%s: the injected error text reached the returned error: %v", on, err)
		}
		if got := scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NULL"); got < left || p.n() > 4-left {
			t.Fatalf("%s: %d unrelayed, %d published (a failed read must publish nothing of its scope)", on, got, p.n())
		}
		if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET relayed_at = NULL, attempts = 0"); err != nil {
			t.Fatal(err)
		}
	}
	f := newFault(e.open(t), "count(*)")
	if lag, err := newRelayDB(t, f, &recPub{}, nil).Health(context.Background(), 0); err == nil || lag.Unrelayed != 0 || f.hits.Load() == 0 {
		t.Fatalf("a failed lag read returned %+v, %v", lag, err)
	}
}

// RULE-11: the publish succeeded and the mark failed, so the rows stay unrelayed and the next pass publishes them again.
func TestCrashAfterPublishRepublishes(t *testing.T) {
	e := startPG(t)
	seed(t, e.admin, uuid.New(), 1, 5, "events-rules")
	p := &recPub{}
	f := newFault(e.open(t), "UPDATE outbox SET relayed_at")
	r := newRelayDB(t, f, p, nil)
	if _, err := r.Sweep(context.Background(), 0); err == nil || p.n() != 5 || f.hits.Load() == 0 {
		t.Fatalf("published %d, err %v", p.n(), err)
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NULL") != 5 {
		t.Fatal("rows were marked although the mark failed")
	}
	f.set("")
	if n, err := r.Sweep(context.Background(), 0); err != nil || n != 5 || p.n() != 10 {
		t.Fatalf("second sweep relayed %d, published %d, err %v", n, p.n(), err)
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NULL") != 0 {
		t.Fatal("rows left unrelayed")
	}
}

// D4: the system role marks and draqen_app inserts the tenant jobs, so publish and mark are two transactions (instance rows keep one). A failed mark
// leaves the jobs queued and the rows unrelayed; the retry republishes them and the dedupe key (outbox id and queue) makes that a no-op.
func TestPostgresPublishThenMarkIsRecoverable(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 5, "events-rules", "events-index")
	d := e.open(t)
	q := queue.NewPostgresWith(d, clock.System(), queue.PGOpts{}, queue.PGConfig{ReapEvery: -1})
	f := newFault(d, "UPDATE outbox SET relayed_at")
	r := newRelayDB(t, f, txPub(t, q), nil)
	if _, err := r.Sweep(context.Background(), 0); err == nil || f.hits.Load() == 0 {
		t.Fatalf("expected the injected mark failure, got %v", err)
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM jobs") != 10 || scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NULL") != 5 {
		t.Fatal("expected the committed jobs and five unrelayed rows after a failed mark")
	}
	f.set("")
	if n, err := r.Sweep(context.Background(), 0); err != nil || n != 5 {
		t.Fatalf("retry relayed %d, err %v", n, err)
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM jobs WHERE kind = 'event.dispatch' AND workspace_id = $1 AND state = 'queued'", ws) != 10 ||
		scalar[int](t, e.admin, "SELECT count(DISTINCT queue) FROM jobs") != 2 || scalar[int](t, e.admin, "SELECT count(*) FROM jobs WHERE queue = 'events-rules' AND group_key IS NULL") != 0 {
		t.Fatal("jobs rows are not 5 events x 2 topics with group keys on the grouped queue")
	}
}

// F2: the Postgres publisher declares what it does (at least once, deduplicated), not atomicity with the mark.
func TestPostgresPublisherDeclaresDedupedMode(t *testing.T) {
	q := queue.NewPostgresWith(startPG(t).open(t), clock.System(), queue.PGOpts{}, queue.PGConfig{ReapEvery: -1})
	if got := txPub(t, q).DeliveryMode(); got != events.ModeDeduped || events.ModeDeduped == events.ModeAtomic {
		t.Fatalf("mode %q", got)
	}
}

// F2: the tenant jobs are inserted in a transaction of their own, so the system transaction (the advisory lock holder) is re-checked immediately before
// that transaction commits. A system connection that fails at that point aborts the tenant transaction: no job is committed, no row is marked.
func TestTenantPublishIsNotCommittedWhenTheSystemConnectionFails(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 5, "events-rules", "events-index")
	d := e.open(t)
	q := queue.NewPostgresWith(d, clock.System(), queue.PGOpts{}, queue.PGConfig{ReapEvery: -1})
	f := newFault(d, "relay-fence")
	r := newRelayDB(t, f, txPub(t, q), nil)
	if _, err := r.Sweep(context.Background(), 0); err == nil || f.hits.Load() == 0 {
		t.Fatalf("expected the injected fence failure (hits %d): %v", f.hits.Load(), err)
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM jobs") != 0 || scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NULL") != 5 {
		t.Fatal("the tenant jobs were committed although the system transaction failed before the commit")
	}
	f.set("")
	if n, err := r.Sweep(context.Background(), 0); err != nil || n != 5 || scalar[int](t, e.admin, "SELECT count(*) FROM jobs") != 10 {
		t.Fatalf("retry relayed %d, err %v", n, err)
	}
}

func txPub(t *testing.T, q queue.Queue) events.ModePublisher {
	t.Helper()
	p, err := eventqueue.NewTxPublisher(q)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
