//go:build dbtest

package eventqueue_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// retentionDays is the documented retention of consumer_inbox (data-model/06 DEC-3, class S: 2 days); the claim window equals it.
const retentionDays = 2

// age plants an earlier claim of (consumer, event) as the superuser with processed_at the given time ago: the controlled clock of these tests.
func (e env) age(t *testing.T, ws uuid.UUID, consumer string, id uuid.UUID, ago time.Duration) {
	t.Helper()
	var w any
	if ws != uuid.Nil {
		w = ws
	}
	if _, err := e.admin.Exec(context.Background(), "INSERT INTO consumer_inbox (consumer, event_id, workspace_id, processed_at) VALUES ($1, $2, $3, now() - $4::interval)",
		consumer, id, w, fmt.Sprintf("%d seconds", int(ago.Seconds()))); err != nil {
		t.Fatal(err)
	}
}

// The window is 48 hours on both paths: the definer function (tenant workspace) and the system statement (instance claims).
func TestInboxWindowIs48Hours(t *testing.T) {
	cases := []struct {
		ago   time.Duration
		first bool
	}{
		{36 * time.Hour, false}, // U85: a redelivery 36 hours after the first claim is a duplicate (it was treated as first with 24 hours)
		{47*time.Hour + 59*time.Minute, false},
		{48*time.Hour + time.Minute, true},
		{49 * time.Hour, true},
	}
	for _, c := range cases {
		for _, opt := range []struct {
			name string
			o    func() (db.TxOptions, uuid.UUID)
		}{
			{"workspace", func() (db.TxOptions, uuid.UUID) { w := uuid.New(); return db.TxOptions{Workspace: w}, w }},
			{"system", func() (db.TxOptions, uuid.UUID) { return db.TxOptions{System: true}, uuid.Nil }},
		} {
			t.Run(fmt.Sprintf("%s/%s", opt.name, c.ago), func(t *testing.T) {
				e := startPG(t)
				d, id := e.open(t), uuid.New()
				o, ws := opt.o()
				e.age(t, ws, "c", id, c.ago)
				got, err := claim(d, o, "c", id, nil)
				if err != nil || got != c.first {
					t.Fatalf("claim %s after the first: first=%v err=%v, want %v", c.ago, got, err, c.first)
				}
			})
		}
	}
}

// A body-constant check only: the claim function carries the 48 hour window and still takes the advisory lock. It does not read a retention
// configuration or a drop job; the retention guarantee is tested against the drop rule in inbox_retention_dbtest_test.go.
func TestInboxFunctionBodyHas48HoursAndTheLock(t *testing.T) {
	e := startPG(t)
	src := scalar[string](t, e.admin, "SELECT prosrc FROM pg_proc WHERE oid = 'ops.claim_consumer_inbox(text, uuid)'::regprocedure")
	want := fmt.Sprintf("interval '%d hours'", retentionDays*24)
	if !strings.Contains(src, want) {
		t.Fatalf("the claim window is not %s:\n%s", want, src)
	}
	if !strings.Contains(src, "pg_advisory_xact_lock") {
		t.Fatal("the claim must keep taking the advisory lock")
	}
}

// Two connections: the first claims and crashes (rolls back) before the handler finished while the second waits on the lock; the redelivery is
// then first, exactly once, and a later redelivery is a duplicate.
func TestInboxCrashBetweenClaimAndHandlerTwoConnections(t *testing.T) {
	e := startPG(t)
	d, ws, id := e.open(t), uuid.New(), uuid.New()
	claimed, release := make(chan struct{}), make(chan struct{})
	res := make(chan error, 1)
	go func() {
		_, err := claim(d, db.TxOptions{Workspace: ws}, "c", id, func() error {
			close(claimed)
			<-release
			return errBoom
		})
		res <- err
	}()
	<-claimed
	second := make(chan bool, 1)
	go func() {
		f, err := claim(d, db.TxOptions{Workspace: ws}, "c", id, nil)
		if err != nil {
			t.Error(err)
		}
		second <- f
	}()
	time.Sleep(300 * time.Millisecond)
	close(release)
	if err := <-res; err == nil {
		t.Fatal("the first transaction must fail")
	}
	if !<-second {
		t.Fatal("the redelivery after a crash must be first")
	}
	if f, _ := claim(d, db.TxOptions{Workspace: ws}, "c", id, nil); f {
		t.Fatal("a later redelivery must be a duplicate")
	}
}
