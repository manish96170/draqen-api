package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

type relayPub struct{}

func (relayPub) Publish(context.Context, ...events.Dispatch) error { return nil }
func (relayPub) DeliveryMode() string                              { return events.ModeFenced }

type dead struct {
	mu  sync.Mutex
	ids []string
}

func (d *dead) record(_ context.Context, dv queue.Delivery, _ error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ids = append(d.ids, dv.Kind)
	return nil
}

func sqsPlan(t *testing.T, out *bytes.Buffer, relay bool, rec boot.DeadRecorder) *boot.Plan {
	t.Helper()
	o := bootest.Ports()
	if relay {
		o.RelayPublisher = relayPub{}
	}
	in := boot.Inputs{Out: out, Options: o, OnDead: rec, Lookup: bootest.Env("AWS_LAMBDA_FUNCTION_NAME", "worker-events", "DB_MODE", "pg",
		"DB_APP_DSN", bootest.DSN, "DB_SYSTEM_DSN", bootest.DSN, "QUEUE_MODE", "sqs", "QUEUE_URL_PREFIX", "https://sqs.local/000000000000/")}
	p, err := boot.NewPlan(in, db.ProfileWorker)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParseRole(t *testing.T) {
	none := func(string) string { return "" }
	if r, err := parseRole([]string{"--role=jobs"}, none); err != nil || r != roleJobs {
		t.Errorf("%v %v", r, err)
	}
	if r, err := parseRole(nil, func(string) string { return "events" }); err != nil || r != roleEvents {
		t.Errorf("env: %v %v", r, err)
	}
	for _, args := range [][]string{nil, {"--role=email"}, {"--bogus"}} {
		if _, err := parseRole(args, none); err == nil {
			t.Errorf("%v must fail", args)
		}
	}
}

func TestQueueOf(t *testing.T) {
	for arn, want := range map[string]string{"arn:aws:sqs:eu-west-1:000000000000:dq-dev-events-sla": "events-sla", "arn:aws:sqs:r:1:dq-dev-events-audit-siem.fifo": "events-audit-siem"} {
		if got, ok := queueOf(arn, "dev"); !ok || got != want {
			t.Errorf("%s: %q %v", arn, got, ok)
		}
	}
	for _, arn := range []string{"", "arn:aws:sqs:r:1:other", "arn:aws:sqs:r:1:dq-prod-events-sla", "arn:aws:sqs:r:1:dq-dev-"} {
		if _, ok := queueOf(arn, "dev"); ok {
			t.Errorf("%q must not parse", arn)
		}
	}
}

func TestSQSWorkerFailsFastNamingB461AndTheMissingRecorder(t *testing.T) {
	_, _, _, err := build(context.Background(), sqsPlan(t, &bytes.Buffer{}, false, (&dead{}).record), roleEvents, true)
	if !errors.Is(err, boot.ErrRelayPublisher) || !strings.Contains(err.Error(), "B46-1") {
		t.Fatalf("relay: %v", err)
	}
	if _, _, _, err := build(context.Background(), sqsPlan(t, &bytes.Buffer{}, true, nil), roleEvents, true); !errors.Is(err, ErrNoDeadRecorder) {
		t.Fatalf("recorder: %v", err)
	}
}

func TestLambdaWorkerRoutesRecordsByQueueAndRecordsDeadOnes(t *testing.T) {
	var out bytes.Buffer
	rec := &dead{}
	ctx, cancel := context.WithCancel(context.Background())
	msg := func(arn string) string {
		return `{"Records":[{"messageId":"m1","receiptHandle":"r","attributes":{"ApproximateReceiveCount":"5"},"eventSourceARN":"` + arn + `",` +
			`"body":"{\"v\":1,\"kind\":\"bogus\",\"workspace_id\":\"00000000-0000-0000-0000-000000000001\",\"meta\":{}}"}]}`
	}
	rt := bootest.NewRuntime(t, cancel, msg("arn:aws:sqs:eu-west-1:000000000000:dq-dev-events-sla"), msg("arn:aws:sqs:eu-west-1:000000000000:dq-dev-jobs-bulk"))
	code := run(ctx, sqsPlan(t, &out, true, rec.record), roleEvents, func(k string) string {
		if k == "AWS_LAMBDA_RUNTIME_API" {
			return rt.Addr()
		}
		return ""
	}, rt.Client())
	if code != 0 {
		t.Fatalf("code %d: %s", code, out.String())
	}
	got := rt.Posted()
	if len(got) != 2 || got[0] != `response {"batchItemFailures":[{"itemIdentifier":"m1"}]}` || !strings.HasPrefix(got[1], "error ") || !strings.Contains(got[1], "queue this role does not serve") {
		t.Fatalf("posted %q", got)
	}
	if len(rec.ids) != 1 || rec.ids[0] != "bogus" {
		t.Errorf("dead recorded %v: a permanent failure at the last receive of the events queue must reach the DLQ recorder and stay in the queue", rec.ids)
	}
}

func TestJobsRoleSealsTheRegistryAndServesAllJobQueues(t *testing.T) {
	var out bytes.Buffer
	in := boot.Inputs{Out: &out, Options: bootest.Ports(), Lookup: bootest.Env("DB_APP_DSN", bootest.DSN, "DB_SYSTEM_DSN", bootest.DSN, "QUEUE_MODE", "postgres")}
	p, err := boot.NewPlan(in, db.ProfileWorker)
	if err != nil {
		t.Fatal(err)
	}
	app, hs, _, err := build(context.Background(), p, roleJobs, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = boot.Flush(context.Background(), app) }()
	if len(hs) != len(boot.JobQueues()) || hs["jobs-bulk"] == nil {
		t.Errorf("handlers %d", len(hs))
	}
}

func TestInvalidRoleInLambdaIsPostedToInitErrorBeforeExit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt := bootest.NewRuntime(t, cancel)
	var out bytes.Buffer
	in := boot.Inputs{Out: &out, Lookup: bootest.Env("AWS_LAMBDA_RUNTIME_API", rt.Addr(), "WORKER_ROLE", "email-"+"SENTINEL")}
	plan, _, code := prepare(ctx, nil, in, rt.Client())
	got := rt.Posted()
	if plan != nil || code == 0 || len(got) != 1 || !strings.HasPrefix(got[0], "init-error ") || !strings.Contains(got[0], "events or jobs") || strings.Contains(got[0], "SENTINEL") {
		t.Fatalf("plan=%v code=%d posted=%q", plan, code, got)
	}
}
