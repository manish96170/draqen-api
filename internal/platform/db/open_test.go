package db

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

const local = "postgres://a:" + secretPW + "@localhost/d?sslmode=require"

func TestProfileRestrictions(t *testing.T) {
	cases := []struct {
		name string
		c    Config
		ok   bool
	}{
		{"api app only", Config{Profile: ProfileAPI, AppDSN: local}, true},
		{"api with auth", Config{Profile: ProfileAPI, AppDSN: local, AuthDSN: local}, true},
		{"api has no system pool", Config{Profile: ProfileAPI, AppDSN: local, SystemDSN: local}, false},
		{"api never gets the owner DSN", Config{Profile: ProfileAPI, AppDSN: local, MigrateDSN: local}, false},
		{"api needs app", Config{Profile: ProfileAPI}, false},
		{"worker app+system", Config{Profile: ProfileWorker, AppDSN: local, SystemDSN: local}, true},
		{"worker needs system", Config{Profile: ProfileWorker, AppDSN: local}, false},
		{"scheduler needs system", Config{Profile: ProfileScheduler, AppDSN: local}, false},
		{"scheduler ok", Config{Profile: ProfileScheduler, AppDSN: local, SystemDSN: local}, true},
		{"migrate only migrate", Config{Profile: ProfileMigrate, MigrateDSN: local}, true},
		{"migrate rejects app", Config{Profile: ProfileMigrate, MigrateDSN: local, AppDSN: local}, false},
		{"migrate needs dsn", Config{Profile: ProfileMigrate}, false},
		{"test app", Config{Profile: ProfileTest, AppDSN: local}, true},
		{"test app+system", Config{Profile: ProfileTest, AppDSN: local, SystemDSN: local}, true},
		{"zero profile fails closed", Config{AppDSN: local}, false},
		{"unknown profile", Config{Profile: "root", AppDSN: local}, false},
		{"unknown mode", Config{Mode: "mysql", Profile: ProfileAPI, AppDSN: local}, false},
		{"pool min above max", Config{Profile: ProfileAPI, AppDSN: local, PoolMax: 2, PoolMin: 3}, false},
		{"router and dsn are exclusive", Config{Profile: ProfileAPI, AppDSN: local, Router: fakeRouter{}}, false},
		{"router alone", Config{Profile: ProfileAPI, Router: fakeRouter{}}, true},
	}
	for _, c := range cases {
		d, err := Open(context.Background(), c.c, clock.System())
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
		if err == nil {
			d.Close()
		}
	}
}

func TestOpenAppliesTheDefaultMode(t *testing.T) {
	c, err := normalize(Config{Profile: ProfileAPI, AppDSN: local})
	if err != nil || c.Mode != ModeNeon || c.PoolMax != 2 || c.WakeRetries != 3 || c.ConnectTimeout != 5*time.Second || c.AcquireTimeout != 3*time.Second {
		t.Fatalf("%+v %v", c, err)
	}
	if c, _ = normalize(Config{Profile: ProfileAPI, AppDSN: local, PoolMax: 9, StmtTimeout: time.Second}); c.PoolMax != 9 || c.StmtTimeout != time.Second {
		t.Fatalf("explicit values win: %+v", c)
	}
}

func TestSystemTxOnAPIProfileFailsBeforeAnyIO(t *testing.T) {
	d, err := Open(context.Background(), Config{Profile: ProfileAPI, AppDSN: local}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := d.WithTx(context.Background(), TxOptions{System: true}, noop); !errors.Is(err, ErrNoSystemPool) {
		t.Fatal(err)
	}
}

func TestOpenNeverDialsAndErrorsHideTheDSN(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback listener")
	}
	defer func() { _ = ln.Close() }()
	var accepted atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			_ = c.Close()
		}
	}()
	dsn := "postgres://a:" + secretPW + "@" + ln.Addr().String() + "/d?sslmode=disable"
	d, err := Open(context.Background(), Config{Mode: ModePG, Profile: ProfileTest, AppDSN: dsn, PoolMin: 2, PoolMax: 4,
		ConnectTimeout: 200 * time.Millisecond, AcquireTimeout: 200 * time.Millisecond, WakeRetries: -0}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	time.Sleep(150 * time.Millisecond)
	if accepted.Load() != 0 {
		t.Fatal("Open must not dial, not even for PoolMin > 0")
	}
	ctx := actorCtx(uuid.New(), uuid.New())
	err = d.WithTx(ctx, TxOptions{}, noop)
	if err == nil || strings.Contains(err.Error(), secretPW) || strings.Contains(err.Error(), ln.Addr().String()) {
		t.Fatalf("a failing first use must not leak the DSN: %v", err)
	}
	var ce *ConnectError
	if !errors.As(err, &ce) && !errors.Is(err, context.DeadlineExceeded) {
		t.Logf("first-use error class: %T", err)
	}
}

func TestCloseIsFinalAndIdempotent(t *testing.T) {
	d, _ := Open(context.Background(), Config{Profile: ProfileWorker, AppDSN: local, SystemDSN: local, AuthDSN: local}, nil)
	d.Close()
	d.Close()
	if err := d.WithTx(actorCtx(uuid.New(), uuid.New()), TxOptions{}, noop); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
}
