//go:build dbtest

package eventqueue_test

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

func newRelay(t *testing.T, e env, p events.Publisher, m *metrics) *events.PGRelay {
	t.Helper()
	return newRelayDB(t, e.open(t), p, m)
}

func newRelayDB(t *testing.T, d db.DB, p events.Publisher, m *metrics) *events.PGRelay {
	t.Helper()
	cfg := events.RelayConfig{DB: d, Publisher: p}
	if m != nil {
		cfg.Metrics = m
	}
	r, err := events.NewRelay(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Rows of three workspaces and the instance, inserted interleaved, are published per workspace in (sync_id, seq) order, once each, by the
// role that owns the row: draqen_app for a workspace, draqen_system for the instance row; then every row is marked.
func TestRelayPublishesInOrderPerWorkspaceAndMarks(t *testing.T) {
	e := startPG(t)
	ws := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	for i := 0; i < 20; i++ {
		for _, w := range ws {
			seed(t, e.admin, w, 100-i, 1, "events-rules") // descending sync ids: insertion order is the opposite of the right order
		}
	}
	seed(t, e.admin, uuid.Nil, 1, 3, "events-config", "events-audit-siem.fifo")
	p := &recPub{}
	r := newRelay(t, e, p, nil)
	n, err := r.Sweep(context.Background(), 0)
	if err != nil || n != 63 {
		t.Fatalf("relayed %d, err %v", n, err)
	}
	if got := scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NULL"); got != 0 {
		t.Fatalf("%d rows left unrelayed", got)
	}
	last := map[uuid.UUID]int{}
	for i, m := range p.got {
		if m.Queue == "events-rules" {
			var s int
			if err := e.admin.QueryRow(context.Background(), `SELECT sync_id FROM outbox WHERE id = $1`, m.DedupeKey[:36]).Scan(&s); err != nil {
				t.Fatal(err)
			}
			if s <= last[m.Workspace] {
				t.Fatalf("workspace %s: sync_id %d after %d", m.Workspace, s, last[m.Workspace])
			}
			last[m.Workspace] = s
			if p.role[i] != "draqen_app" || m.GroupKey == "" {
				t.Fatalf("role %s group %q", p.role[i], m.GroupKey)
			}
		} else if p.role[i] != "draqen_system" || m.Workspace != uuid.Nil {
			t.Fatalf("instance event published by %s for %s", p.role[i], m.Workspace)
		}
	}
	if len(p.got) != 60+6 {
		t.Fatalf("%d messages, want 66 (60 workspace rows, 3 instance rows x 2 topics)", len(p.got))
	}
}

// Two relays on one database never publish a workspace's row twice or out of order (the per-workspace transaction lock).
func TestTwoRelaysKeepOrderAndPublishOnce(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 300, "events-rules")
	p := &recPub{}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		r := newRelay(t, e, p, nil)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := r.Sweep(context.Background(), 0); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if p.n() != 300 {
		t.Fatalf("%d messages for 300 events", p.n())
	}
	prev := 0
	for _, m := range p.got {
		s := scalar[int](t, e.admin, "SELECT sync_id FROM outbox WHERE id = $1", m.DedupeKey[:36])
		if s <= prev {
			t.Fatalf("sync_id %d after %d", s, prev)
		}
		prev = s
	}
}
