package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

type probedFake struct {
	*objectstore.Fake
	probes *atomic.Int32
	err    error
}

func (p probedFake) Probe(context.Context) error { p.probes.Add(1); return p.err }

func s3Inputs(t *testing.T, probeErr error, probes *atomic.Int32, kv ...string) boot.Inputs {
	t.Helper()
	f, err := objectstore.NewFake(clock.System(), objectstore.FullCaps())
	if err != nil {
		t.Fatal(err)
	}
	kv = append([]string{"DB_APP_DSN", bootest.DSN, "DB_SYSTEM_DSN", bootest.DSN, "QUEUE_MODE", "postgres", "OBJECT_STORE", "s3",
		"S3_BUCKET_AUDIT", "acme-audit", "S3_LOCK_BUCKETS", "audit"}, kv...)
	return boot.Inputs{Lookup: bootest.Env(kv...), Out: &bytes.Buffer{}, Options: bootest.Ports(),
		S3: func(context.Context, boot.ObjectConfig, clock.Clock) (boot.StoreProber, error) {
			return probedFake{f, probes, probeErr}, nil
		}}
}

func TestSchedulerStartsWithTheS3StoreProbedAndHandedToTheAuditAnchor(t *testing.T) {
	var probes atomic.Int32
	plan, code := prepare(context.Background(), s3Inputs(t, nil, &probes), &http.Client{})
	if plan == nil || code != 0 || probes.Load() != 1 || plan.Options.Objects == nil {
		t.Fatalf("code=%d probes=%d plan=%v", code, probes.Load(), plan)
	}
	app, s, err := build(context.Background(), plan)
	if err != nil {
		t.Fatalf("the scheduler must build over the S3 store: %v", err)
	}
	defer func() { _ = boot.Flush(context.Background(), app) }()
	if s == nil {
		t.Fatal("no scheduler")
	}
}

func TestSchedulerRefusesToStartWhenTheStoreIsOffMisconfiguredOrFailsItsProbe(t *testing.T) {
	var probes atomic.Int32
	for name, in := range map[string]boot.Inputs{
		"probe fails":        s3Inputs(t, errors.New("no such bucket"), &probes),
		"audit not locked":   s3Inputs(t, nil, &probes, "S3_LOCK_BUCKETS", ""),
		"no audit bucket":    s3Inputs(t, nil, &probes, "S3_BUCKET_AUDIT", "", "S3_BUCKET_FILES", "acme-files", "S3_LOCK_BUCKETS", ""),
		"malformed settings": s3Inputs(t, nil, &probes, "OBJECT_STORE", "gcs"),
	} {
		if plan, code := prepare(context.Background(), in, &http.Client{}); plan != nil || code == 0 {
			t.Errorf("%s: code=%d", name, code)
		}
	}
	in := s3Inputs(t, nil, &probes, "OBJECT_STORE", "")
	plan, code := prepare(context.Background(), in, &http.Client{})
	if code != 0 || plan.Options.Objects != nil {
		t.Fatal("the store is off unless configured")
	}
	if _, _, err := build(context.Background(), plan); !errors.Is(err, ErrNoObjectStore) {
		t.Fatalf("an off store must keep the scheduler from starting: %v", err)
	}
}
