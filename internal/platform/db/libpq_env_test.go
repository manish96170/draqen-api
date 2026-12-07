package db

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

const ownDSN = "postgres://app:" + secretPW + "@localhost/draqen?sslmode=disable"

func clearLibpq(t *testing.T) {
	t.Helper()
	for _, k := range LibpqCredentialKeys {
		t.Setenv(k, "")
	}
}

func TestStrayLibpqCredentialsNeverReachARuntimePool(t *testing.T) {
	for _, k := range LibpqCredentialKeys {
		t.Run(k, func(t *testing.T) {
			clearLibpq(t)
			t.Setenv(k, "owner-value")
			pc, err := buildPoolConfig(testCfg(ModePG), ownDSN, RoleApp)
			if err == nil || pc != nil || !strings.Contains(err.Error(), k) || strings.Contains(err.Error(), "owner-value") {
				t.Fatalf("%s must be refused by name only: %v", k, err)
			}
		})
	}
}

func TestRuntimePoolCredentialsComeOnlyFromTheDSN(t *testing.T) {
	clearLibpq(t)
	pc, err := buildPoolConfig(testCfg(ModePG), ownDSN, RoleApp)
	if err != nil || pc.ConnConfig.User != "app" || pc.ConnConfig.Password != secretPW {
		t.Fatalf("%v", err)
	}
	for name, dsn := range map[string]string{
		"no user":         "postgres://localhost/draqen?sslmode=disable",
		"empty user":      "postgres://:pw@localhost/draqen?sslmode=disable",
		"keyword no user": "host=localhost dbname=d password=x",
		"service":         "postgres://app:x@localhost/d?service=owner",
		"passfile":        "host=localhost user=app passfile=/x/.pgpass",
	} {
		if _, err := buildPoolConfig(testCfg(ModePG), dsn, RoleApp); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
	for _, dsn := range []string{"host=localhost user=app password=x dbname=d", "postgres://app@/d?host=/tmp&sslmode=disable"} {
		if _, err := buildPoolConfig(testCfg(ModePG), dsn, RoleSystem); err != nil {
			t.Errorf("%q: %v", dsn, err)
		}
	}
}

func TestAPasswordFromOutsideTheDSNIsRefused(t *testing.T) {
	clearLibpq(t)
	if err := checkOwnCredentials("postgres://app@localhost/d", &pgconn.Config{Password: "from-passfile"}, RoleApp); err == nil {
		t.Fatal("a password the DSN does not carry must be refused")
	}
	if err := checkOwnCredentials("postgres://app@localhost/d", &pgconn.Config{}, RoleApp); err != nil {
		t.Fatalf("trust auth has no password: %v", err)
	}
}

func TestMigrateRoleKeepsItsOwnDSNHandling(t *testing.T) {
	clearLibpq(t)
	t.Setenv("PGUSER", "owner")
	if _, err := buildPoolConfig(testCfg(ModePG), "postgres://m:p@localhost/d?sslmode=disable", RoleMigrate); err != nil {
		t.Fatalf("the migrate role is not subject to the runtime rule: %v", err)
	}
}
