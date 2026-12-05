package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func fakePlan(t *testing.T, out io.Writer, in boot.Inputs) *boot.Plan {
	t.Helper()
	in.Out = out
	p, err := boot.NewPlan(in, db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func fakeInputs() boot.Inputs {
	return boot.Inputs{Lookup: bootest.Env("DB_APP_DSN", bootest.DSN, "QUEUE_MODE", "postgres"), Options: bootest.Ports()}
}

func TestServerStartsWithAFakeConfigServesHealthAndStopsOnSIGTERM(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := boot.SignalContext(context.Background())
	defer stop()
	done := make(chan int, 1)
	go func() {
		done <- serve(ctx, fakePlan(t, io.Discard, fakeInputs()), ln, func(string) string { return "" })
	}()
	var resp *http.Response
	for i := 0; i < 100; i++ {
		if resp, err = http.Get("http://" + ln.Addr().String() + "/v1/health"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"status":"ok"`) {
		t.Fatalf("health: %d %s", resp.StatusCode, body)
	}
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit code %d after SIGTERM", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no graceful stop after SIGTERM")
	}
}

func TestServerFailsFastWithoutThePorts(t *testing.T) {
	var out bytes.Buffer
	in := boot.Inputs{Lookup: bootest.Env("DB_APP_DSN", bootest.DSN, "QUEUE_MODE", "postgres")}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	if code := serve(context.Background(), fakePlan(t, &out, in), ln, func(string) string { return "" }); code != 1 {
		t.Fatalf("code = %d", code)
	}
	for _, w := range []string{"FlagsSource", "LimiterStore", "Snapshots"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("log lacks %q: %s", w, out.String())
		}
	}
}

func TestListenAddr(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{nil, ":8080"}, {map[string]string{"PORT": "9000"}, ":9000"}, {map[string]string{"PORT": "9000", "HTTP_ADDR": "127.0.0.1:1"}, "127.0.0.1:1"},
	} {
		if got := listenAddr(func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("%v: %q", c.env, got)
		}
	}
}
