//go:build ops

package main

import (
	"context"
	"io"
	"net"
	"sync/atomic"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/devtool"
)

// listener counts connection attempts; it closes each connection at once, so a client fails fast.
func listener(t *testing.T) (port string, n *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	n = new(atomic.Int32)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			n.Add(1)
			_ = c.Close()
		}
	}()
	_, port, _ = net.SplitHostPort(ln.Addr().String())
	return port, n
}

type dockerLog struct{ n atomic.Int32 }

func (d *dockerLog) run(context.Context, devtool.Cmd) error { d.n.Add(1); return nil }

func env(t *testing.T, kv map[string]string, d *dockerLog) devtool.Env {
	return devtool.Env{Root: t.TempDir(), Stdout: io.Discard, Stderr: io.Discard, Getenv: func(k string) string { return kv[k] },
		Run: d.run, Migrate: runMigrate, DSNHosts: dsnHosts, LookPath: func(string) (string, error) { return "", net.UnknownNetworkError("none") }}
}

// Under STAGE=production the database and docker commands refuse before any connection or docker call; the forward-only `migrate status` is
// the positive control that proves the listener sees a connection when one is made.
func TestProductionStageMakesNoConnectionAndNoDockerCall(t *testing.T) {
	port, conns := listener(t)
	dsn := "postgres://draqen_owner:x@127.0.0.1:" + port + "/db?sslmode=disable"
	kv := map[string]string{"STAGE": "production", "DB_MIGRATE_DSN": dsn, "DB_APP_DSN": dsn, "PG_PORT": port}
	for _, args := range [][]string{{"dev", "--stub", "--no-seed"}, {"dev", "--reset"}, {"up"}, {"up", "--down", "--volumes"},
		{"migrate", "down", "-yes"}, {"migrate", "down", "--yes", "-n", "5"}, {"migrate", "repair"}, {"seed"}, {"explain-authz", "--user", "u", "--atom", "a", "--scope", "s"}} {
		d := &dockerLog{}
		if c := devtool.Main(context.Background(), env(t, kv, d), args); c != devtool.ExitFail {
			t.Errorf("%v: exit %d, want refusal", args, c)
		}
		if d.n.Load() != 0 {
			t.Errorf("%v: %d docker calls", args, d.n.Load())
		}
	}
	if conns.Load() != 0 {
		t.Fatalf("%d connection attempts under STAGE=production", conns.Load())
	}
	devtool.Main(context.Background(), env(t, kv, &dockerLog{}), []string{"migrate", "status"})
	if conns.Load() == 0 {
		t.Fatal("control failed: migrate status made no connection, so the listener proves nothing")
	}
}

// dq dev never connects to a database named by the environment, only to its own (PG_PORT) one.
func TestDevConnectsOnlyToItsOwnPostgres(t *testing.T) {
	inheritedPort, inherited := listener(t)
	ownPort, own := listener(t)
	dsn := "postgres://draqen_owner:x@127.0.0.1:" + inheritedPort + "/db?sslmode=disable"
	kv := map[string]string{"STAGE": "dev", "DB_MIGRATE_DSN": dsn, "DB_APP_DSN": dsn, "PG_PORT": ownPort}
	devtool.Main(context.Background(), env(t, kv, &dockerLog{}), []string{"dev", "--stub", "--no-seed", "--timeout", "1s"})
	if inherited.Load() != 0 || own.Load() == 0 {
		t.Fatalf("inherited %d own %d", inherited.Load(), own.Load())
	}
	remote := map[string]string{"STAGE": "dev"}
	if c := devtool.Main(context.Background(), env(t, remote, &dockerLog{}), []string{"dev", "--dsn", "postgres://u:p@db.example.com/d"}); c != devtool.ExitFail {
		t.Fatalf("remote --dsn: exit %d", c)
	}
}

// The review's bypass: the URL host is loopback but a host parameter (or a list, or a fallback) points elsewhere. The driver is asked for the
// effective hosts, so every variant is refused before docker or a connection; a loopback host parameter is fine.
func TestDevDSNHostParameterCannotLeaveLoopback(t *testing.T) {
	port, conns := listener(t)
	for _, q := range []string{"host=192.0.2.1&sslmode=require", "host=127.0.0.1,192.0.2.1", "host=192.0.2.1,127.0.0.1", "hostaddr=192.0.2.1",
		"service=x", "passfile=/tmp/x", "host=db.example.com"} {
		d := &dockerLog{}
		dsn := "postgres://u:p@localhost:" + port + "/db?" + q
		if c := devtool.Main(context.Background(), env(t, map[string]string{"STAGE": "dev"}, d), []string{"dev", "--stub", "--dsn", dsn}); c != devtool.ExitFail {
			t.Errorf("%s: exit %d", q, c)
		}
		if d.n.Load() != 0 {
			t.Errorf("%s: docker called", q)
		}
	}
	if conns.Load() != 0 {
		t.Fatalf("%d connection attempts for refused DSNs", conns.Load())
	}
	d := &dockerLog{}
	ok := "postgres://u:p@localhost:" + port + "/db?sslmode=disable&host=127.0.0.1"
	devtool.Main(context.Background(), env(t, map[string]string{"STAGE": "dev"}, d), []string{"dev", "--stub", "--no-seed", "--timeout", "1s", "--dsn", ok})
	if conns.Load() == 0 || d.n.Load() == 0 {
		t.Fatalf("control: a loopback host parameter must be accepted (conns %d, docker %d)", conns.Load(), d.n.Load())
	}
}

// Stray operands are usage errors (exit 2) before any connection: `down -yes 0` must not be read as a confirmed down.
func TestMigrateOperandsAreRejectedBeforeConnecting(t *testing.T) {
	port, conns := listener(t)
	kv := map[string]string{"STAGE": "dev", "DB_MIGRATE_DSN": "postgres://u:p@127.0.0.1:" + port + "/db?sslmode=disable"}
	for _, args := range [][]string{{"migrate", "down", "-yes", "0"}, {"migrate", "up", "x"}, {"migrate", "status", "x"}, {"migrate", "repair", "x"},
		{"migrate", "new", "platform"}, {"migrate", "new", "a", "b", "c"}, {"migrate", "down", "-yes", "-n", "2", "3"}} {
		if c := devtool.Main(context.Background(), env(t, kv, &dockerLog{}), args); c != devtool.ExitUsage {
			t.Errorf("%v: exit %d, want 2", args, c)
		}
	}
	if conns.Load() != 0 {
		t.Fatalf("%d connections for rejected operands", conns.Load())
	}
}
