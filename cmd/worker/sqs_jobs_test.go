package main

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func jobsSQSPlan(t *testing.T, kv ...string) (*boot.Plan, error) {
	t.Helper()
	o := bootest.Ports()
	o.RelayPublisher = relayPub{}
	kv = append([]string{"AWS_LAMBDA_FUNCTION_NAME", "worker-jobs", "DB_MODE", "pg", "DB_APP_DSN", bootest.DSN, "DB_SYSTEM_DSN", bootest.DSN, "QUEUE_MODE", "sqs",
		"QUEUE_URL_PREFIX", "https://sqs.local/000000000000/"}, kv...)
	in := boot.Inputs{Out: &bytes.Buffer{}, Options: o, OnDead: (&dead{}).record, Lookup: bootest.Env(kv...)}
	return boot.NewPlan(in, db.ProfileWorker)
}

// SQS job delivery is off by default and fails closed: the jobs worker in Lambda with QUEUE_MODE=sqs does not start without the explicit switch, because a
// pointer message would otherwise reach the handler as if it were the payload.
func TestJobsRoleInSQSModeNeedsThePointerSwitch(t *testing.T) {
	p, err := jobsSQSPlan(t)
	if err != nil {
		t.Fatal(err)
	}
	if p.JobsSQS.Enabled {
		t.Fatal("the switch must be off by default")
	}
	if _, _, _, err := build(context.Background(), p, roleJobs, true); !errors.Is(err, ErrJobsSQSOff) {
		t.Fatalf("got %v, want ErrJobsSQSOff", err)
	}
}

func TestJobsRoleInSQSModeServesEveryJobQueueWithThePointerRunner(t *testing.T) {
	p, err := jobsSQSPlan(t, "JOBS_SQS_POINTER", "true", "JOBS_SQS_VISIBILITY_TIMEOUT", "6m")
	if err != nil {
		t.Fatal(err)
	}
	app, hs, ev, err := build(context.Background(), p, roleJobs, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = boot.Flush(context.Background(), app) }()
	if ev != nil || len(hs) != len(boot.JobQueues()) || hs["jobs-bulk"] == nil {
		t.Fatalf("handlers %d, events %v", len(hs), ev)
	}
}

// The events role is not touched by the switch.
func TestEventsRoleIgnoresTheJobsPointerSwitch(t *testing.T) {
	p, err := jobsSQSPlan(t, "JOBS_SQS_POINTER", "true", "JOBS_SQS_VISIBILITY_TIMEOUT", "6m")
	if err != nil {
		t.Fatal(err)
	}
	app, hs, _, err := build(context.Background(), p, roleEvents, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = boot.Flush(context.Background(), app) }()
	if len(hs) == 0 {
		t.Fatal("no events handlers")
	}
}

func TestJobsSQSSwitchIsRefusedOutsideSQSLambda(t *testing.T) {
	for name, kv := range map[string][]string{
		"postgres mode":                 {"QUEUE_MODE", "postgres", "JOBS_SQS_POINTER", "true", "JOBS_SQS_VISIBILITY_TIMEOUT", "6m"},
		"not a boolean":                 {"JOBS_SQS_POINTER", "yes please"},
		"no visibility":                 {"JOBS_SQS_POINTER", "true"},
		"visibility below the lease":    {"JOBS_SQS_POINTER", "true", "JOBS_SQS_VISIBILITY_TIMEOUT", "30s"},
		"visibility above 12h":          {"JOBS_SQS_POINTER", "true", "JOBS_SQS_VISIBILITY_TIMEOUT", "13h"},
		"visibility without the switch": {"JOBS_SQS_VISIBILITY_TIMEOUT", "6m"},
	} {
		if _, err := jobsSQSPlan(t, kv...); err == nil {
			t.Errorf("%s: the plan must refuse", name)
		}
	}
	if p, err := jobsSQSPlan(t, "JOBS_SQS_POINTER", "false"); err != nil || p.JobsSQS.Enabled {
		t.Errorf("an explicit false: %v", err)
	}
}
