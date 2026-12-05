package boot

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestPlanBuildsAPIAndMountsThePlatformRoutes(t *testing.T) {
	p, err := NewPlan(fake("DB_APP_DSN", bootest.DSN, "QUEUE_MODE", "postgres", "RELEASE", "r1", "GIT_SHA", "abc"), db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	app, err := p.Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Flush(context.Background(), app) })
	if p.EventsDeps().Catalogue == nil || p.ObsConfig().Release != "r1" {
		t.Errorf("events deps or obs config not derived from the plan")
	}
}

func TestPlanWrapsSSMOnceAndKeepsIt(t *testing.T) {
	c := &bootest.CountingSSM{Vals: map[string]string{"/dq/app": bootest.DSN}}
	in := fake("DB_APP_DSN_SSM", "/dq/app", "QUEUE_MODE", "postgres")
	in.SSM = c
	p, err := NewPlan(in, db.ProfileAPI)
	if err != nil || p.SSM == nil || p.Options.SSM != p.SSM {
		t.Fatalf("plan %v %v", p, err)
	}
	for range 2 { // a second Build in the same process (warm start) reads nothing again
		app, err := p.Build(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		_ = app.Close(context.Background())
	}
	if c.Calls != 1 {
		t.Errorf("SSM read %d times, want 1", c.Calls)
	}
}

func TestPlanFailsFastListingTheMissingPorts(t *testing.T) {
	in := Inputs{Lookup: bootest.Env("DB_APP_DSN", bootest.DSN, "QUEUE_MODE", "postgres")}
	p, err := NewPlan(in, db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Build(context.Background())
	if err == nil {
		t.Fatal("a process without the ports must not start")
	}
	for _, w := range []string{"Snapshots", "FlagsSource", "LimiterStore", "open items", "no system pool"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error lacks %q: %v", w, err)
		}
	}
}

func TestPlanReportsEveryBadVariable(t *testing.T) {
	_, err := NewPlan(Inputs{Lookup: bootest.Env("QUEUE_MODE", "carrier-pigeon")}, db.ProfileAPI)
	if err == nil || !strings.Contains(err.Error(), "DB_APP_DSN") || !strings.Contains(err.Error(), "QUEUE_MODE") {
		t.Fatalf("err = %v", err)
	}
}

func TestSQSWorkersAndSchedulersNeedARelayPublisher(t *testing.T) {
	kv := []string{"DB_APP_DSN", bootest.DSN, "DB_SYSTEM_DSN", bootest.DSN, "QUEUE_MODE", "sqs", "QUEUE_URLS_JSON", `{"events-sla":"https://q/x"}`}
	for _, prof := range []db.Profile{db.ProfileWorker, db.ProfileScheduler} {
		p, err := NewPlan(fake(kv...), prof)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Build(context.Background()); !errors.Is(err, ErrRelayPublisher) || !strings.Contains(err.Error(), "B46-1") {
			t.Errorf("%s: err = %v", prof, err)
		}
	}
	api, err := NewPlan(fake("DB_APP_DSN", bootest.DSN, "QUEUE_MODE", "sqs", "QUEUE_URLS_JSON", `{"events-sla":"https://q/x"}`), db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	if err := api.checkRelay(); err != nil {
		t.Errorf("api: %v", err)
	}
}

func fake(kv ...string) Inputs { return Inputs{Lookup: bootest.Env(kv...), Options: bootest.Ports()} }
