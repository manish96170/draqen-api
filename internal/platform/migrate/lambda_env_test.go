package migrate

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func envOf(kv ...string) func(string) string {
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return func(k string) string { return m[k] }
}

func TestLambdaDepsReadSecretsOnlyWhenAsked(t *testing.T) {
	var reads []string
	secret := func(_ context.Context, name string) (string, error) {
		reads = append(reads, name)
		return "v:" + name, nil
	}
	d, err := LambdaDepsFromEnv(envOf("DB_MIGRATE_DSN_SSM", "/p/migrate", "DB_BOOTSTRAP_DSN_SSM", "/p/boot", "RELEASE", "1.4.0", "DRAQEN_ROLE_SECRET_REFS", "draqen_app=ssm:/p/app"), secret)
	if err != nil || len(reads) != 0 || d.Release != "1.4.0" || d.BootstrapDSN == nil {
		t.Fatalf("%v reads=%v", err, reads)
	}
	if v, err := d.DSN(context.Background()); err != nil || v != "v:/p/migrate" {
		t.Fatalf("%q %v", v, err)
	}
	if v, err := d.Resolve(context.Background(), d.Refs["draqen_app"]); err != nil || v != "v:/p/app" {
		t.Fatalf("%q %v", v, err)
	}
}

func TestLambdaDepsDirectDSNAndNoBootstrapPrincipal(t *testing.T) {
	d, err := LambdaDepsFromEnv(envOf("DB_MIGRATE_DSN", "postgres://m@h/db", "APP_RELEASE", "2.0.0", "RELEASE", "1.0.0"), nil)
	if err != nil || d.BootstrapDSN != nil || d.Release != "2.0.0" {
		t.Fatalf("%+v %v", d, err)
	}
	if v, err := d.DSN(context.Background()); err != nil || v != "postgres://m@h/db" {
		t.Fatalf("%q %v", v, err)
	}
}

func TestLambdaDepsRefuseBothFormsNeitherAndBadRefs(t *testing.T) {
	d, _ := LambdaDepsFromEnv(envOf("DB_MIGRATE_DSN", "x", "DB_MIGRATE_DSN_SSM", "/p"), nil)
	if _, err := d.DSN(context.Background()); err == nil {
		t.Fatal("both forms must fail")
	}
	d, _ = LambdaDepsFromEnv(envOf(), nil)
	if _, err := d.DSN(context.Background()); err == nil {
		t.Fatal("neither form must fail")
	}
	d, _ = LambdaDepsFromEnv(envOf("DB_MIGRATE_DSN_SSM", "/p"), nil)
	if _, err := d.DSN(context.Background()); err == nil {
		t.Fatal("an SSM name without a reader must fail")
	}
	for _, refs := range []string{"draqen_app=env:PGPASSWORD", "root=ssm:/x", "draqen_app=plain-password", "draqen_app=ssm:/a,draqen_app=ssm:/b"} {
		if _, err := LambdaDepsFromEnv(envOf("DRAQEN_ROLE_SECRET_REFS", refs), nil); err == nil || strings.Contains(err.Error(), "plain-password") {
			t.Errorf("%q: %v", refs, err)
		}
	}
}

func TestLambdaDepsResolverStillRefusesEnvReferencesOfOtherFamilies(t *testing.T) {
	d, _ := LambdaDepsFromEnv(envOf("DRAQEN_X", "pw-value-123456"), func(context.Context, string) (string, error) { return "", errors.New("no") })
	if v, err := d.Resolve(context.Background(), "env:DRAQEN_X"); err != nil || v != "pw-value-123456" {
		t.Fatalf("%q %v", v, err)
	}
	if _, err := d.Resolve(context.Background(), "env:AWS_SECRET_ACCESS_KEY"); err == nil {
		t.Fatal("an AWS_ variable must stay unreadable")
	}
}
