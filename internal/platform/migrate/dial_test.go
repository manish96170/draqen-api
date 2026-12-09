package migrate

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestCheckDSN(t *testing.T) {
	bad := []string{
		"postgres://u@ep-x-pooler.example.org/db?sslmode=require", "postgres://u@proxy.proxy-abc.example.org/db?sslmode=require",
		"postgres://u@pgbouncer.example.org/db?sslmode=require", "postgres://u@db.example.org/db?sslmode=disable", "postgres://u@db.example.org/db?sslmode=prefer",
		"postgres://u@db.example.org/db?sslmode=require&options=-c%20search_path%3Dx", "postgres://u@db.example.org/db?sslmode=require&search_path=x",
		"postgres://u@localhost/db?statement_timeout=0",
	}
	for _, dsn := range bad {
		cfg, err := pgx.ParseConfig(dsn)
		if err != nil {
			t.Fatalf("%s: %v", dsn, err)
		}
		if CheckDSN(cfg) == nil {
			t.Errorf("%s must be refused", dsn)
		}
	}
	for _, dsn := range []string{"postgres://u@db.example.org/db?sslmode=require", "postgres://u@localhost/db?sslmode=disable", "postgres://u@127.0.0.1:5432/db?sslmode=disable"} {
		cfg, _ := pgx.ParseConfig(dsn)
		if err := CheckDSN(cfg); err != nil {
			t.Errorf("%s: %v", dsn, err)
		}
	}
}

func TestCheckRoleRefusesRuntimeRoles(t *testing.T) {
	for _, r := range []string{"draqen_app", "draqen_system", "draqen_worker", "DRAQEN_AUTH", "draqen_authn", "draqen_reporting", "draqen_rollup", "draqen_instance"} {
		if !errors.Is(CheckRole(r, "draqen_migrate"), ErrRole) || !errors.Is(CheckRole("draqen_migrate", r), ErrRole) {
			t.Errorf("%s must be refused as current or session user", r)
		}
	}
	for _, r := range []string{"draqen_owner", "draqen_migrate"} {
		if err := CheckRole(r, r); err != nil {
			t.Errorf("%s: %v", r, err)
		}
	}
	for _, r := range []string{"foreign_app", "postgres", "neondb_owner", "draqen_migrator"} {
		if !errors.Is(CheckRole(r, r), ErrRole) || CheckRole(r, r, r) != nil {
			t.Errorf("%s needs an explicit opt-in", r)
		}
	}
}

func TestDialNeverEchoesTheDSN(t *testing.T) {
	const marker = "PW-MARKER-9f3"
	for _, dsn := range []string{"postgres://u:" + marker + "@127.0.0.1:1/db?sslmode=disable", "postgres://u:" + marker + "@host:notaport/db", "postgres://u:" + marker + "@h-pooler.example.org/db?sslmode=require"} {
		_, err := Dial(context.Background(), dsn, time.Second, time.Second)
		if err == nil || strings.Contains(err.Error(), marker) {
			t.Errorf("%q: error must exist and hide the password: %v", dsn, err)
		}
	}
}

func TestBootstrapMatchesSchemaFile(t *testing.T) {
	_, files, err := Load(os.DirFS("../../../db/migrations"))
	if err != nil || len(files) == 0 || files[0].Module != "platform" || files[0].Version != 20260101000000 {
		t.Fatalf("repo migrations must load, platform schema first: %v", err)
	}
	norm := func(s string) string { return strings.Join(strings.Fields(strings.ReplaceAll(s, ";", " ; ")), " ") }
	want := norm(BootstrapSQL)
	got := norm(strings.Join(files[0].Up[:2], ";"))
	if got != want {
		t.Fatalf("bootstrap SQL and the schema file diverge:\n%s\n%s", got, want)
	}
}
