//go:build dbtest

package queue_test

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// byIDRig is a worker of the SQS pointer path over a real database: the handler of the pointer message resolves the id through the claim function.
type byIDRig struct {
	admin *pgx.Conn
	sys   string
	clk   *testkit.Clock
	q     *queue.PG
	reg   *jobs.Reg
	calls atomic.Int32
	h     queue.Handler
}

func newByIDRig(t *testing.T, kinds map[string]jobs.Func) *byIDRig {
	t.Helper()
	admin, app, sys := startPG(t)
	d := openDB(t, app, sys)
	r := &byIDRig{admin: admin, sys: sys, clk: newClock(), reg: jobs.NewRegistry()}
	for k, f := range kinds {
		r.reg.Register(k, func(ctx context.Context, run jobs.Run) error { r.calls.Add(1); return f(ctx, run) })
	}
	r.reg.Seal()
	r.q = queue.NewPostgresWith(d, r.clk, queue.PGOpts{}, queue.PGConfig{ReapEvery: -1, WorkerID: "sqs"})
	r.h = jobs.NewPointerRunner(r.q, &jobs.Runner{Reg: r.reg, DB: d, Clock: r.clk})
	return r
}

// deliver hands the handler the SQS message of a job: the pointer, and a forged workspace and kind that must never be used.
func (r *byIDRig) deliver(id uuid.UUID, forged uuid.UUID) error {
	body, _ := json.Marshal(map[string]any{"v": 1, "job_id": id})
	return r.h(context.Background(), queue.Delivery{ID: "sqs-message", Message: queue.Message{Queue: "jobs-bulk", Kind: "test.off", WorkspaceID: forged, Payload: body}})
}
