//go:build dbtest

package queue_test

import (
	"bufio"
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
)

func childWorker(t *testing.T) {
	d := openDB(t, os.Getenv("DRAQEN_REVIEW_APP"), os.Getenv("DRAQEN_REVIEW_SYS"))
	q := queue.NewPostgresWith(d, newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{Lease: time.Second, ReapEvery: -1})
	_ = q.Subscribe(context.Background(), "jobs-bulk", func(context.Context, queue.Delivery) error {
		fmt.Println("REVIEW_CLAIMED")
		select {}
	}, queue.SubOpts{})
}

// A real worker process claims a grouped job and is killed at the OS level inside its handler; another pool reaps and completes it.
func TestReview2WorkerProcessKill(t *testing.T) {
	if os.Getenv("DRAQEN_REVIEW_CHILD") == "1" {
		childWorker(t)
		return
	}
	admin, app, sys := startPG(t)
	clk := newClock()
	q := queue.NewPostgresWith(openDB(t, app, sys), clk, queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{Lease: time.Second, ReapEvery: -1})
	m := msg("jobs-bulk", "test.noop", uuid.New(), "{}")
	m.GroupKey = "process-crash"
	if err := q.Publish(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestReview2WorkerProcessKill$")
	cmd.Env = append(os.Environ(), "DRAQEN_REVIEW_CHILD=1", "DRAQEN_REVIEW_APP="+app, "DRAQEN_REVIEW_SYS="+sys)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() }()
	lines := make(chan string, 1)
	go func() { line, _ := bufio.NewReader(out).ReadString('\n'); lines <- line }()
	select {
	case line := <-lines:
		if strings.TrimSpace(line) != "REVIEW_CLAIMED" {
			t.Fatalf("child did not enter handler: %q", line)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("worker did not claim")
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	clk.Advance(10 * time.Second)
	if n, err := q.Reap(context.Background()); err != nil || n != 1 {
		t.Fatalf("reaper: %d %v", n, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { return nil }, queue.SubOpts{})
	}()
	eventually(t, "replacement finishes the killed process's job", func() bool { return count(t, admin, "state = 'succeeded' AND attempts = 2") == 1 })
	cancel()
	<-done
}

func startPooler(t *testing.T, sys string) string {
	u, err := url.Parse(sys)
	if err != nil {
		t.Fatal(err)
	}
	name := "dq-u14f2-pool-" + strings.ReplaceAll(uuid.NewString(), "-", "")
	network, pgName, cleanNet, err := dockerargs.Bridge(u.Host, "dq-u14f2-")
	if err != nil {
		dockerreq.Unavailable(t, "cannot bridge postgres to pgbouncer: %v", err)
		return ""
	}
	t.Cleanup(cleanNet)
	out, err := exec.Command("docker", "run", "-d", "--rm", "--name", name, "--network", network, "-p", "127.0.0.1::5432", "-e", "DB_HOST="+pgName, "-e", "DB_PORT=5432",
		"-e", "DB_USER=draqen_system", "-e", "DB_PASSWORD=syspw", "-e", "DB_NAME=postgres", "-e", "AUTH_TYPE=scram-sha-256", "-e", "POOL_MODE=transaction",
		"-e", "MAX_PREPARED_STATEMENTS=100", "edoburu/pgbouncer:1.22.1-p0").CombinedOutput()
	if err != nil {
		dockerreq.Unavailable(t, "pgbouncer image unavailable: %s", out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-fv", name).Run() })
	port, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		t.Fatal(err)
	}
	u.Host = strings.TrimSpace(strings.Split(string(port), "\n")[0])
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for ctx.Err() == nil {
		if c, e := pgx.Connect(ctx, u.String()); e == nil {
			ok := c.Ping(ctx) == nil
			_ = c.Close(ctx)
			if ok {
				return u.String()
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("pgbouncer unavailable")
	return ""
}

// Transaction-mode pooling: the group lock is a transaction lock, so it cannot outlive its transaction on a pooled backend.
func TestReview2PgBouncerTransactionMode(t *testing.T) {
	admin, app, sys := startPG(t)
	sys = startPooler(t, sys)
	q := queue.NewPostgresWith(openDB(t, app, sys), newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	m := msg("jobs-bulk", "test.noop", uuid.New(), "{}")
	m.GroupKey = "group"
	if err := q.Publish(context.Background(), m, m); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	workCtx, stop := context.WithCancel(context.Background())
	go func() {
		defer close(done)
		_ = q.Subscribe(workCtx, "jobs-bulk", func(context.Context, queue.Delivery) error { return nil }, queue.SubOpts{Concurrency: 4})
	}()
	eventually(t, "two grouped jobs finish through the transaction pooler", func() bool { return count(t, admin, "state = 'succeeded'") == 2 })
	stop()
	<-done
}
