//go:build dbtest

package eventqueue_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

const marker = "secret-marker-7f3a"

// seed inserts n outbox rows of workspace ws (NULL for the zero uuid) with sync ids from..from+n-1, as the superuser (what a committed Unit leaves).
func seed(t testing.TB, admin *pgx.Conn, ws uuid.UUID, from, n int, topics ...string) {
	t.Helper()
	var w any
	if ws != uuid.Nil {
		w = ws
	}
	_, err := admin.Exec(context.Background(), `WITH g AS (SELECT gen_random_uuid() id, i FROM generate_series($2::int, $2::int + $3::int - 1) i)
 INSERT INTO outbox (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key)
 SELECT id, now(), $1::uuid, i, 0, 'issue.created', 'issue', id, 'issue:' || id, $4::text[],
  jsonb_build_object('schema_version', 1, 'id', id, 'type', 'issue.created', 'workspace_id', coalesce($1::uuid, '00000000-0000-0000-0000-000000000000'::uuid),
   'entity', jsonb_build_object('type', 'issue', 'id', id, 'key', null, 'version', null), 'occurred_at', now(), 'depth', 0, 'chain_id', id,
   'payload', jsonb_build_object('v', 1, 'note', $5::text)), 'ik:' || id FROM g`, w, from, n, topics, marker)
	if err != nil {
		t.Fatal(err)
	}
}

func scalar[T any](t testing.TB, admin *pgx.Conn, sql string, args ...any) (v T) {
	t.Helper()
	if err := admin.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// recPub records what the relay publishes, with the database role that did it, and can fail on demand. Publishing is not transactional
// here, which is exactly the SQS shape: a failure after the send leaves the row unrelayed (RULE-11).
// DeliveryMode: a recording fake that publishes like the Postgres adapter, inside the tenant transaction the relay opens for a workspace.
func (*recPub) DeliveryMode() string { return events.ModeDeduped }

type recPub struct {
	mu   sync.Mutex
	got  []events.Dispatch
	role []string
	fail func(events.Dispatch) error
}

func (p *recPub) Publish(ctx context.Context, msgs ...events.Dispatch) error {
	var role string
	if ti, ok := db.TxInfoFrom(ctx); ok {
		_ = ti.Q.QueryRow(ctx, "SELECT current_user").Scan(&role)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range msgs {
		if p.fail != nil {
			if err := p.fail(m); err != nil {
				return err
			}
		}
		p.got, p.role = append(p.got, m), append(p.role, role)
	}
	return nil
}

func (p *recPub) n() int { p.mu.Lock(); defer p.mu.Unlock(); return len(p.got) }

type metrics struct {
	mu sync.Mutex
	v  map[string]float64
	d  []obs.Dim
}

func (m *metrics) Count(_ context.Context, n string, v float64, d ...obs.Dim) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.v == nil {
		m.v = map[string]float64{}
	}
	m.v[n] += v
	m.d = append(m.d, d...)
}
func (m *metrics) Timing(context.Context, string, time.Duration, ...obs.Dim) {}
func (m *metrics) get(n string) float64                                      { m.mu.Lock(); defer m.mu.Unlock(); return m.v[n] }

var errBoom = errors.New("publish refused")

func (e env) open(t *testing.T) db.DB {
	t.Helper()
	d, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileWorker, AppDSN: e.app, SystemDSN: e.sys, PoolMax: 40,
		ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}
