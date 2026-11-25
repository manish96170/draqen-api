//go:build dbtest

package eventqueue_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// A row that cannot be published is charged (attempts, doubling next_attempt_at, capped at 5 min), the rows behind it in its workspace wait
// (order), other workspaces are not held back, and after the cause is gone the workspace continues in order.
func TestFailedRowBacksOffAndHoldsItsWorkspaceOnly(t *testing.T) {
	e := startPG(t)
	a, b := uuid.New(), uuid.New()
	seed(t, e.admin, a, 1, 3, "events-rules")
	seed(t, e.admin, b, 1, 2, "events-rules")
	bad := scalar[string](t, e.admin, "SELECT id::text FROM outbox WHERE workspace_id = $1 AND sync_id = 2", a)
	p := &recPub{}
	p.fail = func(m events.Dispatch) error {
		if m.DedupeKey[:36] == bad {
			return errBoom
		}
		return nil
	}
	r := newRelay(t, e, p, nil)
	if _, err := r.Sweep(context.Background(), 0); err == nil {
		t.Fatal("a failed publish must be reported")
	}
	row := func() (att int, secs float64) {
		if err := e.admin.QueryRow(context.Background(), "SELECT attempts, extract(epoch FROM next_attempt_at - now())::float8 FROM outbox WHERE id = $1", bad).Scan(&att, &secs); err != nil {
			t.Fatal(err)
		}
		return
	}
	if att, secs := row(); att != 1 || secs < 0 || secs > 2 {
		t.Fatalf("after one failure: attempts %d, next in %.1fs", att, secs)
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE workspace_id = $1 AND relayed_at IS NOT NULL", b) != 2 {
		t.Fatal("a failing workspace held back another one")
	}
	before := p.n()
	if _, err := r.Sweep(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	if got := scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE workspace_id = $1 AND relayed_at IS NOT NULL", a); got != 1 || p.n() != before+1 {
		t.Fatalf("workspace a: %d relayed (want 1: the row before the failure, nothing behind it), %d new messages", got, p.n()-before)
	}
	for i := 2; i <= 4; i++ { // doubling: 1 s, 2 s, 4 s
		if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET next_attempt_at = now() WHERE id = $1", bad); err != nil {
			t.Fatal(err)
		}
		_, _ = r.Sweep(context.Background(), 0)
		if att, secs := row(); att != i || secs > float64(int(1)<<(i-1))+0.5 || secs < float64(int(1)<<(i-1))-1.5 {
			t.Fatalf("failure %d: attempts %d, next in %.1fs", i, att, secs)
		}
	}
	p.fail = nil
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET next_attempt_at = now() WHERE id = $1", bad); err != nil {
		t.Fatal(err)
	}
	if n, err := r.Sweep(context.Background(), 0); err != nil || n != 2 {
		t.Fatalf("recovery relayed %d, err %v", n, err)
	}
	if tail := p.got[len(p.got)-2:]; tail[0].DedupeKey[:36] != bad || tail[1].Workspace != a {
		t.Fatalf("the failed row must go before the row behind it: %v", tail)
	}
}

// With one workspace per pass, a workspace that is blocked (its first row in back-off) cannot starve the others (round robin).
func TestBlockedWorkspaceDoesNotStarveOthers(t *testing.T) {
	e := startPG(t)
	blocked := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	seed(t, e.admin, blocked, 1, 1, "events-rules")
	seed(t, e.admin, blocked, 2, 1, "events-rules")
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET next_attempt_at = now() + interval '1 hour', attempts = 1 WHERE sync_id = 1"); err != nil {
		t.Fatal(err)
	}
	others := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	for _, w := range others {
		seed(t, e.admin, w, 1, 2, "events-rules")
	}
	r, err := events.NewRelay(events.RelayConfig{DB: e.open(t), Publisher: &recPub{}, PerPass: 1})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	go r.Run(ctx)
	for scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NOT NULL") < 6 {
		if ctx.Err() != nil {
			t.Fatal("other workspaces starved behind a blocked one")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE workspace_id = $1 AND relayed_at IS NOT NULL", blocked) != 0 {
		t.Fatal("a row behind a row in back-off was relayed")
	}
}

func TestPausedRelayRelaysNothingWithoutError(t *testing.T) {
	e := startPG(t)
	seed(t, e.admin, uuid.New(), 1, 2, "events-rules")
	if _, err := e.admin.Exec(context.Background(), "INSERT INTO outbox_relay_state (relay_name, topics, paused) VALUES ('outbox', '{}', true)"); err != nil {
		t.Fatal(err)
	}
	p := &recPub{}
	r := newRelay(t, e, p, nil)
	if n, err := r.Sweep(context.Background(), 0); err != nil || n != 0 || p.n() != 0 {
		t.Fatalf("paused relay relayed %d, err %v", n, err)
	}
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox_relay_state SET paused = false"); err != nil {
		t.Fatal(err)
	}
	if n, err := r.Sweep(context.Background(), 0); err != nil || n != 2 {
		t.Fatalf("after resume relayed %d, err %v", n, err)
	}
}

// The back-off is capped at 5 minutes however many attempts failed (attempts is a smallint: it saturates, it does not overflow).
func TestBackoffIsCappedAtFiveMinutes(t *testing.T) {
	e := startPG(t)
	seed(t, e.admin, uuid.New(), 1, 1, "events-rules")
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET attempts = 32767"); err != nil {
		t.Fatal(err)
	}
	r := newRelay(t, e, &recPub{fail: func(events.Dispatch) error { return errBoom }}, nil)
	_, _ = r.Sweep(context.Background(), 0)
	var secs float64
	var att int
	if err := e.admin.QueryRow(context.Background(), "SELECT extract(epoch FROM next_attempt_at - now())::float8, attempts FROM outbox").Scan(&secs, &att); err != nil {
		t.Fatal(err)
	}
	if secs > 300.5 || secs < 290 || att != 32001 {
		t.Fatalf("next in %.1fs after %d attempts, want about 300 s", secs, att)
	}
}
