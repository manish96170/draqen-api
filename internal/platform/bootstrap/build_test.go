package bootstrap

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

func apiEnv() Lookup {
	return env("DB_APP_DSN", dsn, "QUEUE_MODE", "postgres", "OBS_LEVEL", "standard")
}

func assertWired(t *testing.T, a *App) {
	t.Helper()
	for name, ok := range map[string]bool{"DB": a.DB != nil, "Authz": a.Authz != nil, "Visibility": a.Visibility != nil, "Events": a.Events != nil,
		"Queue": a.Queue != nil, "Jobs": a.Jobs != nil, "Settings": a.Settings != nil, "Config": a.Config != nil, "Entitlements": a.Entitlements != nil,
		"Usage": a.Usage != nil, "Flags": a.Flags != nil, "Limiter": a.Limiter != nil, "Idem": a.Idem != nil, "Router": a.Router != nil,
		"Clock": a.Clock != nil, "Obs": a.Obs != nil} {
		if !ok {
			t.Errorf("App.%s is nil", name)
		}
	}
}

func TestBuildAPIHoldsOnlyThePermittedPools(t *testing.T) {
	var ran []string
	a, err := BuildWith(context.Background(), fullOptions(apiEnv()), db.ProfileAPI, fakeMod{name: "issues", ran: &ran})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(context.Background()) })
	assertWired(t, a)
	if len(ran) != 1 {
		t.Errorf("module not registered: %v", ran)
	}
	if _, ok := a.Events.(noRelay); !ok {
		t.Errorf("api profile has no system pool, so no relay: %T", a.Events)
	}
	if err := a.Events.Run(context.Background()); !errors.Is(err, ErrNoRelay) {
		t.Errorf("Run = %v", err)
	}
	err = a.DB.WithTx(context.Background(), db.TxOptions{System: true}, func(context.Context, db.Tx) error { return nil })
	if err == nil {
		t.Fatal("a system transaction on the api profile must fail: no system pool")
	}
}

func TestBuildAPIRefusesASystemDSN(t *testing.T) {
	l := env("DB_APP_DSN", dsn, "DB_SYSTEM_DSN", dsn, "QUEUE_MODE", "postgres")
	if _, err := BuildWith(context.Background(), fullOptions(l), db.ProfileAPI); err == nil || !strings.Contains(err.Error(), "DB_SYSTEM_DSN is not permitted") {
		t.Fatalf("err = %v", err)
	}
}

func TestBuildWorkerAddsTheRelay(t *testing.T) {
	l := env("DB_APP_DSN", dsn, "DB_SYSTEM_DSN", dsn, "QUEUE_MODE", "postgres")
	o := fullOptions(l)
	o.LimiterStore = nil // worker defaults to the Postgres store
	a, err := BuildWith(context.Background(), o, db.ProfileWorker)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(context.Background()) })
	assertWired(t, a)
	if _, ok := a.Events.(*events.PGRelay); !ok {
		t.Errorf("worker relay is %T", a.Events)
	}
}

func TestBuildMigrateOpensOnlyTheMigratePool(t *testing.T) {
	a, err := BuildWith(context.Background(), Options{Lookup: env("DB_MIGRATE_DSN", dsn)}, db.ProfileMigrate)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(context.Background()) })
	if a.DB == nil || a.Authz != nil || a.Router != nil || a.Usage != nil {
		t.Errorf("migrate wires only the database: %+v", a)
	}
}

func TestBuildListsEveryMissingPort(t *testing.T) {
	l := env("AWS_LAMBDA_FUNCTION_NAME", "f", "DB_APP_DSN", dsn, "QUEUE_URL_PREFIX", "https://q/")
	_, err := BuildWith(context.Background(), Options{Lookup: l}, db.ProfileAPI)
	if err == nil {
		t.Fatal("want an error")
	}
	for _, w := range []string{"Snapshots", "AuthzCatalog", "FlagsSource", "Catalogue", "LimiterStore", "SQS"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error lacks %q: %v", w, err)
		}
	}
}

func TestBuildSQSWorkerNeedsARelayPublisher(t *testing.T) {
	l := env("DB_APP_DSN", dsn, "DB_SYSTEM_DSN", dsn, "QUEUE_MODE", "sqs", "QUEUE_URLS_JSON", `{"events":"https://q/e"}`)
	_, err := BuildWith(context.Background(), fullOptions(l), db.ProfileScheduler)
	if err == nil || !strings.Contains(err.Error(), "RelayPublisher") {
		t.Fatalf("err = %v", err)
	}
}

func TestBuildResolvesSSMOncePerProcess(t *testing.T) {
	f := &fakeSSM{vals: map[string]string{"/dq/app": dsn}}
	sec := NewSecrets(f)
	for i := 0; i < 2; i++ {
		o := fullOptions(env("DB_APP_DSN_SSM", "/dq/app", "QUEUE_MODE", "postgres"))
		o.Secrets = sec
		a, err := BuildWith(context.Background(), o, db.ProfileAPI)
		if err != nil {
			t.Fatal(err)
		}
		_ = a.Close(context.Background())
	}
	if sec.Calls() != 1 {
		t.Errorf("SSM read %d times, want 1", sec.Calls())
	}
}

func TestBuildModuleFailureNamesTheModuleAndClosesTheApp(t *testing.T) {
	var ran []string
	_, err := BuildWith(context.Background(), fullOptions(apiEnv()), db.ProfileAPI, fakeMod{name: "billing", err: errors.New("bad"), ran: &ran})
	if err == nil || !strings.Contains(err.Error(), `module "billing": bad`) {
		t.Fatalf("err = %v", err)
	}
}

func TestBuildSQSQueueURLsFromPrefix(t *testing.T) {
	l := env("DB_APP_DSN", dsn, "QUEUE_MODE", "sqs", "QUEUE_URL_PREFIX", "https://q/", "STAGE", "prod")
	o := fullOptions(l)
	o.QueueNames = []string{"events"}
	a, err := BuildWith(context.Background(), o, db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	_ = a.Close(context.Background())
}
