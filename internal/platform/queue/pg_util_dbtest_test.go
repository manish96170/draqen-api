//go:build dbtest

package queue_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

type rec struct {
	mu   sync.Mutex
	n    map[string]float64
	dims []obs.Dim
}

func (r *rec) Count(_ context.Context, name string, v float64, d ...obs.Dim) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.n == nil {
		r.n = map[string]float64{}
	}
	r.n[name] += v
	r.dims = append(r.dims, d...)
}
func (r *rec) Timing(context.Context, string, time.Duration, ...obs.Dim) {}
func (r *rec) get(n string) float64                                      { r.mu.Lock(); defer r.mu.Unlock(); return r.n[n] }

func newClock() *testkit.Clock { return testkit.NewClock(time.Now().UTC().Truncate(time.Second)) }

type jobRow struct {
	State, LockedBy, LastError string
	Attempts                   int
}

func rowOf(t *testing.T, admin *pgx.Conn, id string) jobRow {
	t.Helper()
	var r jobRow
	err := admin.QueryRow(context.Background(), `SELECT state, attempts, coalesce(locked_by, ''), coalesce(last_error, '') FROM jobs WHERE id = $1`, id).
		Scan(&r.State, &r.Attempts, &r.LockedBy, &r.LastError)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func count(t *testing.T, admin *pgx.Conn, where string) (n int) {
	t.Helper()
	if err := admin.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE `+where).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func msg(q, kind string, ws uuid.UUID, payload string) queue.Message {
	return queue.Message{Queue: q, Kind: kind, WorkspaceID: ws, Payload: []byte(payload)}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timeout waiting for %s", what)
}

func idOf(n int) string { return fmt.Sprintf("%d", n) }
