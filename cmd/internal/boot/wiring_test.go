package boot

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/flags"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func getter(kv ...string) func(string) string {
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return func(k string) string { return m[k] }
}

func lookup(kv ...string) bootstrap.Lookup {
	g := getter(kv...)
	return func(k string) (string, bool) { v := g(k); return v, v != "" }
}

func TestParseCatchUp(t *testing.T) {
	for _, c := range []struct {
		name   string
		kv     []string
		pool   int32
		lambda bool
		want   CatchUpConfig
		bad    bool
	}{
		{name: "unset is off", pool: 10},
		{name: "false is off", kv: []string{"EVENTS_CATCHUP", "false"}, pool: 10},
		{name: "explicit true, default two slots", kv: []string{"EVENTS_CATCHUP", "true"}, pool: 10, want: CatchUpConfig{true, 2}},
		{name: "small pool shrinks the default", kv: []string{"EVENTS_CATCHUP", "true"}, pool: 2, want: CatchUpConfig{true, 1}},
		{name: "max within half the pool", kv: []string{"EVENTS_CATCHUP", "true", "EVENTS_CATCHUP_MAX", "5"}, pool: 10, want: CatchUpConfig{true, 5}},
		{name: "max above half the pool", kv: []string{"EVENTS_CATCHUP", "true", "EVENTS_CATCHUP_MAX", "6"}, pool: 10, bad: true},
		{name: "max zero", kv: []string{"EVENTS_CATCHUP", "true", "EVENTS_CATCHUP_MAX", "0"}, pool: 10, bad: true},
		{name: "max not a number", kv: []string{"EVENTS_CATCHUP", "true", "EVENTS_CATCHUP_MAX", "x"}, pool: 10, bad: true},
		{name: "max without the switch", kv: []string{"EVENTS_CATCHUP_MAX", "2"}, pool: 10, bad: true},
		{name: "pool of one", kv: []string{"EVENTS_CATCHUP", "true"}, pool: 1, bad: true},
		{name: "malformed switch", kv: []string{"EVENTS_CATCHUP", "yes please"}, pool: 10, bad: true},
		{name: "lambda has no loop", kv: []string{"EVENTS_CATCHUP", "true"}, pool: 10, lambda: true, bad: true},
	} {
		got, err := parseCatchUp(getter(c.kv...), c.pool, c.lambda)
		if (err != nil) != c.bad || got != c.want {
			t.Errorf("%s: %+v %v", c.name, got, err)
		}
	}
}

func TestParseObjectsValidatesBucketsAndLocks(t *testing.T) {
	if c, err := parseObjects(getter()); c != nil || err != nil {
		t.Fatalf("unset must be off: %v %v", c, err)
	}
	good := []string{"OBJECT_STORE", "s3", "S3_BUCKET_AUDIT", "acme-audit", "S3_BUCKET_FILES", "acme.files", "S3_LOCK_BUCKETS", "audit", "S3_PATH_STYLE", "true"}
	c, err := parseObjects(getter(good...))
	if err != nil || c.S3.Buckets[objectstore.Audit] != "acme-audit" || len(c.S3.LockBuckets) != 1 || !c.PathStyle {
		t.Fatalf("%+v %v", c, err)
	}
	for name, kv := range map[string][]string{
		"unknown store":  {"OBJECT_STORE", "gcs"},
		"no bucket":      {"OBJECT_STORE", "s3"},
		"bad name":       {"OBJECT_STORE", "s3", "S3_BUCKET_AUDIT", "Bad_Name"},
		"double dot":     {"OBJECT_STORE", "s3", "S3_BUCKET_AUDIT", "a..b"},
		"unknown lock":   {"OBJECT_STORE", "s3", "S3_BUCKET_AUDIT", "acme-audit", "S3_LOCK_BUCKETS", "nope"},
		"unmapped lock":  {"OBJECT_STORE", "s3", "S3_BUCKET_AUDIT", "acme-audit", "S3_LOCK_BUCKETS", "files"},
		"duplicate lock": {"OBJECT_STORE", "s3", "S3_BUCKET_AUDIT", "acme-audit", "S3_LOCK_BUCKETS", "audit,audit"},
	} {
		if _, err := parseObjects(getter(kv...)); err == nil {
			t.Errorf("%s must be refused", name)
		}
	}
	if err := c.Require([]objectstore.Bucket{objectstore.Audit}, []objectstore.Bucket{objectstore.Audit}); err != nil {
		t.Error(err)
	}
	if c.Require([]objectstore.Bucket{objectstore.Mail}, nil) == nil || c.Require(nil, []objectstore.Bucket{objectstore.Files}) == nil {
		t.Error("Require must name a missing bucket and a missing lock")
	}
}

type txSpy struct {
	db.DB
	got []db.TxOptions
}

func (s *txSpy) WithTx(_ context.Context, o db.TxOptions, _ func(context.Context, db.Tx) error) error {
	s.got = append(s.got, o)
	return errors.New("stop")
}

func TestFlagsForUsesTheSystemPoolOnlyWhereOneExists(t *testing.T) {
	if f, err := flagsFor(getter(), db.ProfileWorker); f != nil || err != nil {
		t.Fatal("unset must be off")
	}
	if _, err := flagsFor(getter("FLAGS_SOURCE", "mem"), db.ProfileWorker); err == nil {
		t.Fatal("an unknown source must be refused")
	}
	for p, wantSystem := range map[db.Profile]bool{db.ProfileWorker: true, db.ProfileScheduler: true, db.ProfileAPI: false} {
		f, err := flagsFor(getter("FLAGS_SOURCE", "pg"), p)
		if err != nil {
			t.Fatal(err)
		}
		spy := &txSpy{}
		src, err := f(spy)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := src.(*flags.PgSource); !ok {
			t.Fatalf("%T", src)
		}
		_, _ = src.Load(context.Background(), uuid.Nil)
		if len(spy.got) != 1 || spy.got[0].System != wantSystem || !spy.got[0].ReadOnly {
			t.Errorf("%s: %+v", p, spy.got)
		}
	}
}

func TestPlanCarriesTheExplicitSwitches(t *testing.T) {
	in := Inputs{Lookup: lookup("DB_APP_DSN", "postgres://u:pw@127.0.0.1:1/d", "DB_SYSTEM_DSN", "postgres://u:pw@127.0.0.1:1/d", "QUEUE_MODE", "postgres",
		"FLAGS_SOURCE", "pg", "EVENTS_CATCHUP", "true", "OBJECT_STORE", "s3", "S3_BUCKET_AUDIT", "acme-audit")}
	p, err := NewPlan(in, db.ProfileWorker)
	if err != nil || p.Options.FlagsFor == nil || !p.CatchUp.Enabled || p.Objects == nil {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := NewPlan(Inputs{Lookup: in.Lookup, Options: bootstrap.Options{FlagsSource: nopFlags{}}}, db.ProfileWorker); err != nil {
		t.Fatal(err)
	}
	q, _ := NewPlan(Inputs{Lookup: lookup("DB_APP_DSN", "postgres://u:pw@127.0.0.1:1/d", "DB_SYSTEM_DSN", "postgres://u:pw@127.0.0.1:1/d", "QUEUE_MODE", "postgres")}, db.ProfileWorker)
	if q.Options.FlagsFor != nil || q.CatchUp.Enabled || q.Objects != nil {
		t.Fatal("every port is off unless configured")
	}
}

type nopFlags struct{}

func (nopFlags) Load(context.Context, uuid.UUID) ([]flags.Flag, error) { return nil, nil }
