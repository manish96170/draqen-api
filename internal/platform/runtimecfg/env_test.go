package runtimecfg_test

import (
	"os"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/runtimecfg"
)

func load(t *testing.T, env []string, edit func(string) string) (*runtimecfg.Result, error) {
	t.Helper()
	raw, err := os.ReadFile("../../../deploy/examples/draqen.vm.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	if edit != nil {
		doc = edit(doc)
	}
	return runtimecfg.Load(runtimecfg.Options{Path: "m.yaml", Environ: env, ReadFile: func(string) ([]byte, error) { return []byte(doc), nil }})
}

func TestPrecedenceDefaultsFileEnv(t *testing.T) {
	// default: the vm example omits scheduler.tick and sets pool 10; remove the file value to see the default, then override by env.
	res, err := load(t, nil, func(s string) string { return strings.Replace(s, "  pool: { max: 10 }\n", "", 1) })
	if err != nil || res.Config.DB.Pool.Max != 10 || res.Config.Realtime.Push != "inproc-sse" {
		t.Fatalf("default: %v %+v", err, res)
	}
	res, err = load(t, nil, nil)
	if err != nil || res.Config.Scheduler.Source != "systemd" {
		t.Fatalf("file beats default: %v", err)
	}
	res, err = load(t, []string{"DRAQEN__SCHEDULER__SOURCE=http", "DRAQEN__DB__POOL__MAX=3", "DRAQEN__EDGE__TRUSTED_PROXIES=10.0.0.0/8, 192.168.0.0/16",
		"DRAQEN__OBJECTS__BUCKETS__FILES=dq-env-files", "DRAQEN__OBJECTS__PATH_STYLE=true", "UNRELATED=1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := res.Config
	if c.Scheduler.Source != "http" || c.DB.Pool.Max != 3 || len(c.Edge.TrustedProxies) != 2 || c.Objects.Buckets.Files != "dq-env-files" || !c.Objects.PathStyle {
		t.Fatalf("env beats file: %+v", c)
	}
	res, err = load(t, []string{"DRAQEN_PROFILE=vm", "DRAQEN__SCHEDULER__SOURCE="}, func(s string) string { return strings.Replace(s, "profile: vm", "profile: compose", 1) })
	if err != nil || res.Config.Profile != "vm" || res.Config.Scheduler.Source != "systemd" {
		t.Fatalf("alias and empty value: %v %+v", err, res)
	}
}

func TestEnvOnlyLikeLambda(t *testing.T) {
	env := []string{"DRAQEN__VERSION=1", "DRAQEN__PROFILE=fargate", "DRAQEN__DB__APP_DSN_REF=ssm:///x/app", "DRAQEN__KEYS__KEK_REF=alias/k",
		"DRAQEN__OBJECTS__BUCKETS__FILES=dq-f", "DRAQEN__OBJECTS__BUCKETS__EXPORTS=dq-e"}
	res, err := runtimecfg.Load(runtimecfg.Options{Environ: env, ReadFile: func(string) ([]byte, error) { return nil, os.ErrNotExist }})
	if err != nil || res.Config.Queue.Provider != "postgres" {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestBadEnvNames(t *testing.T) {
	for _, tc := range []struct{ env, code string }{
		{"DRAQEN__QUEUE__PROVIDR=x", runtimecfg.CodeUnknownEnv}, {"DRAQEN__DB__PASSWORD=hunter2", runtimecfg.CodeInlineSecret},
		{"DRAQEN__DB__MIGRATE_DSN=x", runtimecfg.CodeOwnerDSN}, {"DRAQEN__DB__POOL__MAX=abc", runtimecfg.CodeBadEnv},
		{"DRAQEN__DB__POOL__MAX=0", runtimecfg.CodeBadEnv}, {"DRAQEN__OBJECTS__PATH_STYLE=maybe", runtimecfg.CodeBadEnv},
	} {
		_, err := load(t, []string{tc.env}, nil)
		if err == nil || !strings.Contains(err.Error(), tc.code) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", tc.env, err)
		}
	}
	if _, err := load(t, []string{"DRAQEN__QUEUE__PROVIDER=nonsense"}, nil); err == nil {
		t.Error("env value is validated like a file value")
	}
}

func TestRuntimeNeverReadsPGOrOwnerVariables(t *testing.T) {
	for _, v := range db.LibpqVars {
		if !runtimecfg.Denied(v) {
			t.Errorf("%s not denied", v)
		}
	}
	for _, v := range []string{"DB_MIGRATE_DSN", "DB_MIGRATE_DSN_SSM", "DB_MIGRATE_DSN_SECRET_ARN"} {
		if !runtimecfg.Denied(v) {
			t.Errorf("%s not denied", v)
		}
	}
	// PG* and owner DSN variables in the environment are neither read nor turned into configuration
	res, err := load(t, []string{"PGPASSWORD=x", "PGHOST=h", "DB_MIGRATE_DSN=x"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k := range runtimecfg.Compile(&res.Config, "") {
		if runtimecfg.Denied(k) {
			t.Errorf("compiled env holds %s", k)
		}
	}
}

func TestCompileAgainstBootstrap(t *testing.T) {
	raw, err := os.ReadFile("../../../deploy/examples/draqen.lambda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	res, err := runtimecfg.Load(runtimecfg.Options{Path: "l.yaml", ReadFile: func(string) ([]byte, error) { return raw, nil }})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []db.Profile{db.ProfileAPI, db.ProfileWorker, db.ProfileScheduler} {
		env := runtimecfg.Compile(&res.Config, string(p))
		if env["QUEUE_MODE"] != "sqs" || env["S3_BUCKET_FILES"] != "dq-example-files" || env["AUDIT_ANCHOR_MODE"] != "lock" || env["DRAQEN_PROFILE"] != "lambda" {
			t.Fatalf("compiled form: %v", env)
		}
		lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok || k == "AWS_LAMBDA_FUNCTION_NAME" }
		if _, err := bootstrap.LoadFrom(func(k string) (string, bool) {
			if k == "AWS_LAMBDA_FUNCTION_NAME" {
				return "f", true
			}
			return lookup(k)
		}, p); err != nil {
			t.Errorf("%s: bootstrap refuses the compiled environment: %v", p, err)
		}
	}
	if _, ok := runtimecfg.Compile(&res.Config, string(db.ProfileAPI))["DB_SYSTEM_DSN_SSM"]; ok {
		t.Error("api profile receives the system DSN reference")
	}
	if _, ok := runtimecfg.Compile(&res.Config, string(db.ProfileMigrate))["DB_APP_DSN_SSM"]; ok {
		t.Error("migrate profile receives runtime references")
	}
}
