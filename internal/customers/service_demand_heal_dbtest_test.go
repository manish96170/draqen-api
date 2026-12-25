//go:build dbtest

package customers_test

import (
	"context"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// noRetryDB disables the deadlock retry of WithTx so a victim surfaces as SQLSTATE 40P01.
type noRetryDB struct{ db.DB }

func (n noRetryDB) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	o.Retry = -1
	return n.DB.WithTx(ctx, o, fn)
}

// P1-2: the healer must take the issue row BEFORE it inserts the support row. The insert reaches the issue's KEY SHARE only through the foreign key AFTER the row
// exists, so a healer that inserts first holds an uncommitted support row while it waits for the issue. An issue writer that holds the issue FOR UPDATE and then
// creates the same support row waits on that insert: a cycle (SQLSTATE 40P01, one of the two is the victim). With the prelock the healer waits first holding
// nothing, the writer's insert and commit go through, and the healer then finds the row.
func TestHealWaitsForTheIssueBeforeItInsertsTheSupportRow(t *testing.T) {
	q := newReqRig(t, "hl1", nil)
	l := newLockRigWith(t, q.rig)
	r := q.req(t, "admin", q.c1, "a")
	q.owner(t, `INSERT INTO customer_request_issues (workspace_id, request_id, issue_id, customer_id) VALUES (':WS:', '`+r.String()+`', '`+q.issue(2).String()+`', '`+q.c1.String()+`');
DELETE FROM issue_support WHERE issue_id = '`+q.issue(2).String()+`'`)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM issues WHERE id = $1 FOR UPDATE`, q.issue(2)) // an issue writer
	var wg sync.WaitGroup
	var herr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		j := q.job()
		j.DB = noRetryDB{q.h}
		herr = j.Run(deadline(t, q.rig), (&runRec{}).run(q.ws, map[string]string{"trigger": "nightly"}))
	}()
	l.waiters(t, 1) // the healer is waiting for the issue
	l.exec(t, `INSERT INTO issue_support (workspace_id, issue_id, team_id) SELECT workspace_id, id, team_id FROM issues WHERE id = $1 ON CONFLICT DO NOTHING`, q.issue(2))
	l.exec(t, `COMMIT`)
	wg.Wait()
	if deadlocked(herr) {
		t.Fatalf("deadlock between the healer and an issue writer: %v", herr)
	}
}
