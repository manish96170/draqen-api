package main

import (
	"bytes"
	"context"
	"encoding/json"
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
	code, posted := serveMigrate(t, f, `{"RequestType":"Create","ResourceProperties":{"ServiceToken":"t"}}`, `{"RequestType":"Update","PhysicalResourceId":"pid","ResourceProperties":{"Contract":"true"}}`, `{"RequestType":"Delete","PhysicalResourceId":"pid"}`)
	if code != 0 || len(posted) != 3 || len(f.got) != 2 {
		t.Fatalf("code %d posted %q runs %d", code, posted, len(f.got))
	}
	if f.got[0].Contract || !f.got[1].Contract || f.got[0].DSN == "" || f.got[0].Release != "1.4.0" {
		t.Fatalf("%+v", f.got)
	}
	if !strings.Contains(posted[0], `"PhysicalResourceId":"draqen-migrate"`) || !strings.Contains(posted[0], `"Applied":2`) || !strings.Contains(posted[1], `"PhysicalResourceId":"pid"`) || !strings.Contains(posted[2], `"PhysicalResourceId":"pid"`) {
		t.Fatalf("%q", posted)
	}
}

func TestMigrateProfileFailureFailsTheInvocationWithoutDetail(t *testing.T) {
	f := &fakeRun{err: errors.New("password=hunter2")}
	_, posted := serveMigrate(t, f, `{"RequestType":"Create","ResourceProperties":{}}`)
	if len(posted) != 1 || !strings.HasPrefix(posted[0], "error ") || strings.Contains(posted[0], "hunter2") {
		t.Fatalf("%q", posted)
	}
}

func TestMigrateProfileRefusesAnAppDSNAndOutsideLambda(t *testing.T) {
	var out bytes.Buffer
	f := &fakeRun{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt := bootest.NewRuntime(t, cancel, `{"RequestType":"Create","ResourceProperties":{}}`)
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

func handle(t *testing.T, f *fakeRun, ev string) (customResourceResult, error) {
	t.Helper()
	var e customResourceEvent
	if err := json.Unmarshal([]byte(ev), &e); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	return handleEvent(context.Background(), migrateInputs("x", &out), f.run, e)
}

func TestHandleEventRefusesMalformedEventsWithoutTouchingTheDatabase(t *testing.T) {
	bad := map[string]string{
		"empty type":       `{"RequestType":"","ResourceProperties":{"Contract":true}}`,
		"missing type":     `{"ResourceProperties":{"Contract":true}}`,
		"unknown type":     `{"RequestType":"Replace","ResourceProperties":{"Contract":true}}`,
		"lower case type":  `{"RequestType":"create","ResourceProperties":{}}`,
		"contract maybe":   `{"RequestType":"Create","ResourceProperties":{"Contract":"maybe"}}`,
		"contract number":  `{"RequestType":"Update","ResourceProperties":{"Contract":1}}`,
		"contract null":    `{"RequestType":"Update","ResourceProperties":{"Contract":null}}`,
		"contract TRUE":    `{"RequestType":"Update","ResourceProperties":{"Contract":"TRUE"}}`,
		"missing props":    `{"RequestType":"Create"}`,
		"props not object": `{"RequestType":"Update","ResourceProperties":"Contract"}`,
		"props array":      `{"RequestType":"Update","ResourceProperties":[true]}`,
		"props null":       `{"RequestType":"Create","ResourceProperties":null}`,
	}
	for name, ev := range bad {
		f := &fakeRun{}
		if _, err := handle(t, f, ev); err == nil || len(f.got) != 0 {
			t.Errorf("%s: err=%v runs=%d", name, err, len(f.got))
		}
	}
}

func TestHandleEventContractAcceptsBoolsAndStrings(t *testing.T) {
	for in, want := range map[string]bool{`true`: true, `"true"`: true, `false`: false, `"false"`: false} {
		f := &fakeRun{}
		if _, err := handle(t, f, `{"RequestType":"Update","PhysicalResourceId":"p","ResourceProperties":{"ServiceToken":"x","Contract":`+in+`}}`); err != nil || len(f.got) != 1 || f.got[0].Contract != want {
			t.Errorf("%s: %v %+v", in, err, f.got)
		}
	}
	f := &fakeRun{}
	if _, err := handle(t, f, `{"RequestType":"Create","ResourceProperties":{}}`); err != nil || f.got[0].Contract {
		t.Fatalf("absent Contract means expand only: %v %+v", err, f.got)
	}
}

func TestHandleEventDeleteNeverReadsPropertiesAndEchoesTheID(t *testing.T) {
	for _, props := range []string{``, `,"ResourceProperties":"garbage"`, `,"ResourceProperties":{"Contract":"maybe"}`, `,"ResourceProperties":[1]`} {
		f := &fakeRun{}
		res, err := handle(t, f, `{"RequestType":"Delete","PhysicalResourceId":"orig-id"`+props+`}`)
		if err != nil || res.PhysicalResourceID != "orig-id" || len(f.got) != 0 {
			t.Errorf("%q: %v %+v runs=%d", props, err, res, len(f.got))
		}
	}
	if res, err := handle(t, &fakeRun{}, `{"RequestType":"Delete"}`); err != nil || res.PhysicalResourceID != physicalID {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestHandleEventPhysicalIDs(t *testing.T) {
	if res, err := handle(t, &fakeRun{}, `{"RequestType":"Create","PhysicalResourceId":"ignored","ResourceProperties":{}}`); err != nil || res.PhysicalResourceID != physicalID {
		t.Fatalf("create: %v %+v", err, res)
	}
	if res, err := handle(t, &fakeRun{}, `{"RequestType":"Update","PhysicalResourceId":"kept","ResourceProperties":{}}`); err != nil || res.PhysicalResourceID != "kept" {
		t.Fatalf("update: %v %+v", err, res)
	}
}
