//go:build dbtest

package customers_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// P2-5: a REAL batch holds the shared config lock (hook between the lock and the commit); the PUT must wait on exactly that advisory key, then proceed.
func TestHealthConfigSaveWaitsForARealBatch(t *testing.T) {
	r, _ := healthRig(t, "hrace2")
	r.put(t, "admin", cfgIn(true))
	entered, release := make(chan struct{}), make(chan struct{})
	jobDone, putDone := make(chan error, 1), make(chan error, 1)
	b, _ := json.Marshal(customers.HealthPayload{Mode: "workspace"})
	job := customers.HealthJob{DB: r.h, AfterConfigLock: func() { close(entered); <-release }}
	go func() { jobDone <- job.Run(r.ctx, jobs.Run{Workspace: r.ws, Payload: b}) }()
	<-entered
	in := cfgIn(false)
	go func() { _, e := r.svc.PutHealthConfig(r.ctx, r.actor("admin"), in); putDone <- e }()
	waitHealthLockWaiter(t, r)
	select {
	case e := <-putDone:
		t.Fatalf("the save did not wait for the batch: %v", e)
	default:
	}
	close(release)
	if e := <-jobDone; e != nil {
		t.Fatal(e)
	}
	if e := <-putDone; e != nil {
		t.Fatal(e)
	}
}

// waitHealthLockWaiter polls pg_locks (bounded) for an ungranted advisory lock on the health config key of THIS workspace.
func waitHealthLockWaiter(t *testing.T, r *rig) {
	t.Helper()
	cn := r.ownerConn(t)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		if err := cn.QueryRow(bg, `SELECT count(*) FROM pg_locks l, (SELECT hashtextextended($1::text, 0) AS k) h
WHERE l.locktype = 'advisory' AND NOT l.granted AND l.database = (SELECT oid FROM pg_database WHERE datname = current_database())
  AND l.classid::bigint = ((h.k >> 32) & 4294967295) AND l.objid::bigint = (h.k & 4294967295) AND l.objsubid = 1`, "customers.health:"+r.ws.String()).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 1 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the save never waited on the health config lock")
}
