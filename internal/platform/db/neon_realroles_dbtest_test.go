//go:build dbtest

package db_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// wakeProxy fronts PgBouncer and closes the first n inbound connections unread (a connect failure before the first statement, as a Neon
// wake); every dial is counted.
type wakeProxy struct {
	addr           string
	dials, dropped atomic.Int64
}

func startWakeProxy(t *testing.T, target string, n int64) *wakeProxy {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &wakeProxy{addr: l.Addr().String()}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			p.dials.Add(1)
			if p.dropped.Load() < n {
				p.dropped.Add(1)
				_ = c.Close()
				continue
			}
			s, err := net.Dial("tcp", target)
			if err != nil {
				_ = c.Close()
				continue
			}
			go func() { _, _ = io.Copy(s, c); _ = s.Close() }()
			go func() { _, _ = io.Copy(c, s); _ = c.Close() }()
		}
	}()
	return p
}

// openReal is db.Open on the real roles: a testkit clone (real migrations, draqen_app) through PgBouncer and the wake proxy.
func openReal(t *testing.T, failFirst int64, wakeRetries int) (db.DB, *wakeProxy) {
	t.Helper()
	d := testkit.NewDB(t)
	bu, err := url.Parse(startBouncer(t, d.DSN()))
	if err != nil {
		t.Fatal("invalid DSN (value withheld)")
	}
	p := startWakeProxy(t, bu.Host, failFirst)
	bu.Host = p.addr
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: bu.String(), PoolMax: 1,
		ConnectTimeout: 5 * time.Second, AcquireTimeout: 10 * time.Second, WakeRetries: wakeRetries}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h, p
}

func actorCtx(ws uuid.UUID) context.Context {
	return reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: ws, UserID: uuid.New(), MemberType: "internal", ActorType: "user"})
}

// Real db.WithTx over the pooler: the role audit passes, the real app.set_context runs first, two injected wake failures are retried
// (2 dropped dials, then success), fn runs once, and the row seeded for the tenant is invisible to another tenant.
func TestRealWithTxWakeRetryCounted(t *testing.T) {
	h, p := openReal(t, 2, 3)
	ws, calls := uuid.New(), 0
	err := h.WithTx(actorCtx(ws), db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		calls++
		var got string
		if err := tx.QueryRow(ctx, "SELECT current_setting('app.workspace_id', true)").Scan(&got); err != nil || got != ws.String() {
			t.Errorf("workspace GUC not set by the real set_context (sqlstate error %v)", err != nil)
		}
		_, err := tx.Exec(ctx, "SELECT ops.next_sync_id() WHERE $1::uuid IS NOT NULL", ws)
		return err
	})
	if err != nil || calls != 1 || p.dropped.Load() != 2 || p.dials.Load() < 3 {
		t.Fatalf("err=%v fn runs=%d dropped=%d dials=%d, want fn once, 2 dropped, >=3 dials", err, calls, p.dropped.Load(), p.dials.Load())
	}
	rows := func(as uuid.UUID) (n int) {
		_ = h.Read(actorCtx(as), func(ctx context.Context, q db.Querier) error {
			return q.QueryRow(ctx, "SELECT count(*) FROM workspace_sync WHERE workspace_id = $1", ws).Scan(&n)
		})
		return n
	}
	if own, other := rows(ws), rows(uuid.New()); own != 1 || other != 0 {
		t.Fatalf("own tenant sees %d rows, another tenant %d, want 1 and 0", own, other)
	}
}

// The retry budget is exact: with WakeRetries 1 and a dead endpoint there are 2 dials, a ConnectError, and fn never runs.
func TestRealWakeBudgetExhausted(t *testing.T) {
	h, p := openReal(t, 1<<30, 1)
	calls := 0
	err := h.WithTx(actorCtx(uuid.New()), db.TxOptions{}, func(context.Context, db.Tx) error { calls++; return nil })
	var ce *db.ConnectError
	if !errors.As(err, &ce) || calls != 0 || p.dials.Load() != 2 {
		t.Fatalf("err is ConnectError: %v, fn runs=%d, dials=%d, want true, 0, 2", errors.As(err, &ce), calls, p.dials.Load())
	}
}

var neonConnString = regexp.MustCompile(`(?i)postgres(ql)?://[^\s"']*@[^\s"']*neon\.tech`)

// The opt-in smoke stays OFF: the reviewed endpoint list has no id and no non-test file carries a Neon connection string.
func TestNeonSmokeStaysOff(t *testing.T) {
	root := "../../.."
	allow, err := os.ReadFile(filepath.Join(root, "deploy/neon/spikes_endpoints.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(allow), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			t.Fatal("deploy/neon/spikes_endpoints.txt lists an endpoint: the owner enables the smoke by changing this test in the same review")
		}
	}
	_ = filepath.WalkDir(filepath.Join(root, "deploy"), func(path string, e os.DirEntry, err error) error {
		if b, rerr := os.ReadFile(path); err == nil && !e.IsDir() && rerr == nil && neonConnString.Match(b) {
			t.Errorf("%s carries a Neon connection string", filepath.Base(path))
		}
		return nil
	})
}
