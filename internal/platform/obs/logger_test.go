package obs

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var (
	t0   = time.Date(2026, 1, 2, 3, 4, 5, 6000000, time.UTC)
	wsID = uuid.MustParse("11111111-1111-4111-8111-111111111111")
	usID = uuid.MustParse("22222222-2222-4222-8222-222222222222")
	chID = uuid.MustParse("33333333-3333-4333-8333-333333333333")
)

func testCtx() context.Context {
	ctx := reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: wsID, UserID: usID, MemberType: "internal", ActorType: "user"})
	ctx = reqctx.WithMeta(ctx, &reqctx.Meta{RequestID: "req-1", ChainID: chID, ChainDepth: 2, Clock: clock.Fake(t0)})
	return WithRoute(ctx, "/v1/issues/{id}")
}

func newTestCore(lvl Level) (*Core, *bytes.Buffer) {
	var b bytes.Buffer
	return NewCore(Config{Out: &b, Release: "r1", Stage: "test", Level: StaticLevel(lvl), Clock: clock.Fake(t0)}), &b
}

func TestGoldenLogLine(t *testing.T) {
	c, b := newTestCore(Standard)
	c.Logger(testCtx()).Info("served", "op", "issues.get", "status", 200, "duration_ms", 12.5)
	want := `{"ts":"2026-01-02T03:04:05.006Z","level":"info","msg":"served","request_id":"req-1","workspace_id":"11111111-1111-4111-8111-111111111111",` +
		`"user_id":"22222222-2222-4222-8222-222222222222","actor_type":"user","member_type":"internal","route":"/v1/issues/{id}",` +
		`"chain_id":"33333333-3333-4333-8333-333333333333","chain_depth":2,"release":"r1","stage":"test","op":"issues.get","status":200,"duration_ms":12.5}` + "\n"
	if b.String() != want {
		t.Fatalf("got  %s\nwant %s", b.String(), want)
	}
}

func TestLogFieldsOfSpec(t *testing.T) {
	c, b := newTestCore(Standard)
	c.Logger(testCtx()).Info("x", "op", "o", "status", 1, "duration_ms", 1, "queue", "q", "job_id", "j")
	var m map[string]any
	if err := json.Unmarshal(b.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"ts", "level", "msg", "request_id", "workspace_id", "user_id", "actor_type", "member_type", "route", "op",
		"status", "duration_ms", "chain_id", "queue", "job_id", "release"} {
		if _, ok := m[k]; !ok {
			t.Errorf("field %s missing in %v", k, m)
		}
	}
}

func TestLevelFilter(t *testing.T) {
	for _, tc := range []struct {
		lvl  Level
		want int
	}{{Minimal, 2}, {Standard, 3}, {Full, 4}, {Level(9), 3}, {Level(-1), 3}} {
		c, b := newTestCore(tc.lvl)
		l := c.Logger(context.Background())
		l.Debug("d")
		l.Info("i")
		l.Warn("w")
		l.Error("e")
		if n := strings.Count(b.String(), "\n"); n != tc.want {
			t.Errorf("level %v: %d lines, want %d", tc.lvl, n, tc.want)
		}
	}
}

func TestLevelIsLive(t *testing.T) {
	var b bytes.Buffer
	cur := Minimal
	c := NewCore(Config{Out: &b, Level: func() Level { return cur }})
	l := c.Logger(context.Background())
	l.Info("a")
	cur = Standard
	l.Info("b")
	if strings.Count(b.String(), "\n") != 1 || !strings.Contains(b.String(), `"b"`) {
		t.Fatalf("live level not applied: %q", b.String())
	}
}

func TestConcurrentLoggingLinesIntact(t *testing.T) {
	c, b := newTestCore(Standard)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				c.Logger(testCtx()).Info("m", "j", j)
			}
		}()
	}
	wg.Wait()
	for _, ln := range strings.Split(strings.TrimSpace(b.String()), "\n") {
		if !json.Valid([]byte(ln)) {
			t.Fatalf("interleaved line: %q", ln)
		}
	}
}

func TestConfigureAndZeroConfig(t *testing.T) {
	var b bytes.Buffer
	Configure(Config{Out: &b, Level: StaticLevel(Full)})
	defer Configure(Config{})
	if CurrentLevel() != Full {
		t.Fatal("CurrentLevel not Full")
	}
	Logger(context.Background()).Debug("d")
	if b.Len() == 0 {
		t.Fatal("global logger silent")
	}
	Configure(Config{})
	if CurrentLevel() != DefaultLevel {
		t.Fatal("zero config must take DefaultLevel")
	}
}
