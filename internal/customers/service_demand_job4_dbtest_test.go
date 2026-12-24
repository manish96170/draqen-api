//go:build dbtest

package customers_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
)

func TestReconcileRetryChunksRenewAndCheckTheContext(t *testing.T) {
	q := newReqRig(t, "rc5", nil)
	r := q.req(t, "admin", q.c1, "a")
	q.link(t, r, 1)
	q.link(t, r, 2)
	q.link(t, r, 3)
	q.owner(t, `UPDATE issue_support SET demand_request_count = 9`)
	tx, err := q.ownerConn(t).Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(bg) }()
	if _, err = tx.Exec(bg, `SELECT 1 FROM issue_support WHERE issue_id = ANY($1) FOR UPDATE`, []uuid.UUID{q.issue(1), q.issue(2), q.issue(3)}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(q.ctx)
	defer cancel()
	j := q.job()
	j.Batch = 1
	rr := &runRec{}
	j.BeforeRetry = func(pass int) {
		if pass == 0 {
			rr.cancel, rr.after = cancel, rr.progress+1
		}
	}
	err = j.Run(ctx, rr.run(q.ws, map[string]string{"trigger": "nightly"}))
	if err == nil || isErr(err, customers.ErrDemandRetryLater) {
		t.Fatalf("a cancel inside the retry pass must surface the context error: %v", err)
	}
}
