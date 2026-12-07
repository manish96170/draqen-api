package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

type fakeRun struct {
	got []migrate.UpParams
	err error
}

func (f *fakeRun) run(_ context.Context, p migrate.UpParams) ([]migrate.Record, error) {
	f.got = append(f.got, p)
	return []migrate.Record{{}, {}}, f.err
}

func migrateInputs(api string, out *bytes.Buffer, kv ...string) boot.Inputs {
	return boot.Inputs{Out: out, Lookup: bootest.Env(append([]string{"AWS_LAMBDA_RUNTIME_API", api, "AWS_LAMBDA_FUNCTION_NAME", "migrate",
		"DB_PROFILE", "migrate", "DB_MODE", "pg", "DB_MIGRATE_DSN", "postgres://m@h/db", "RELEASE", "1.4.0"}, kv...)...)}
}

func serveMigrate(t *testing.T, f *fakeRun, events ...string) (int, []string) {
	t.Helper()
	var out bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt := bootest.NewRuntime(t, cancel, events...)
	code := runMigrateProfile(ctx, migrateInputs(rt.Addr(), &out), rt.Client(), f.run)
	return code, rt.Posted()
}

func TestMigrateProfileRunsUpOnCreateAndUpdateAndNothingOnDelete(t *testing.T) {
	f := &fakeRun{}
	code, posted := serveMigrate(t, f, `{"RequestType":"Create"}`, `{"RequestType":"Update","ResourceProperties":{"Contract":true}}`, `{"RequestType":"Delete"}`)
	if code != 0 || len(posted) != 3 || len(f.got) != 2 {
		t.Fatalf("code %d posted %q runs %d", code, posted, len(f.got))
	}
	if f.got[0].Contract || !f.got[1].Contract || f.got[0].DSN == "" || f.got[0].Release != "1.4.0" {
		t.Fatalf("%+v", f.got)
	}
	if !strings.Contains(posted[0], `"PhysicalResourceId":"draqen-migrate"`) || !strings.Contains(posted[0], `"Applied":2`) || !strings.Contains(posted[2], "draqen-migrate") {
		t.Fatalf("%q", posted)
	}
}

func TestMigrateProfileFailureFailsTheInvocationWithoutDetail(t *testing.T) {
	f := &fakeRun{err: errors.New("password=hunter2")}
	_, posted := serveMigrate(t, f, `{"RequestType":"Create"}`)
	if len(posted) != 1 || !strings.HasPrefix(posted[0], "error ") || strings.Contains(posted[0], "hunter2") {
		t.Fatalf("%q", posted)
	}
}

func TestMigrateProfileRefusesAnAppDSNAndOutsideLambda(t *testing.T) {
	var out bytes.Buffer
	f := &fakeRun{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt := bootest.NewRuntime(t, cancel, `{"RequestType":"Create"}`)
	in := migrateInputs(rt.Addr(), &out, "DB_APP_DSN", "postgres://a@h/db")
	if code := runMigrateProfile(ctx, in, rt.Client(), f.run); code != 2 || len(f.got) != 0 || !strings.HasPrefix(rt.Posted()[0], "init-error") {
		t.Fatalf("code %d %q", code, rt.Posted())
	}
	if code := runMigrateProfile(ctx, migrateInputs("", &out), &http.Client{}, f.run); code != 2 {
		t.Fatalf("code %d", code)
	}
	if !isMigrateProfile(func(string) string { return "migrate" }) || isMigrateProfile(func(string) string { return "api" }) {
		t.Fatal("DB_PROFILE selects the profile")
	}
}
