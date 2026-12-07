package boot

import (
	"context"
	"strconv"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

// MigrateRun applies migrations; migrate.Up is the only production implementation (a test injects a fake).
type MigrateRun func(ctx context.Context, p migrate.UpParams) ([]migrate.Record, error)

const (
	envMigrateDSN = "DB_MIGRATE_DSN"
	envOnBoot     = "MIGRATE_ON_BOOT"
)

// bootStages are the stages where MIGRATE_ON_BOOT may run (the same set `dq` treats as safe for a developer machine). Anywhere else the
// deploy runs the custom-resource profile before traffic shifts, so a process that asks for it fails closed.
var bootStages = map[string]bool{"": true, "dev": true, "local": true, "test": true}

// MigrateDSN reads the direct migration DSN: DB_MIGRATE_DSN, or the SSM parameter named by DB_MIGRATE_DSN_SSM (one of the two, not both).
func MigrateDSN(ctx context.Context, lookup bootstrap.Lookup, ssm bootstrap.SSMAPI) (string, error) {
	get := func(k string) string { v, _ := lookup(k); return strings.TrimSpace(v) }
	direct, ref := get(envMigrateDSN), get(envMigrateDSN+"_SSM")
	switch {
	case direct != "" && ref != "":
		return "", &SafeError{Class: "config", Msg: "set only one of DB_MIGRATE_DSN and DB_MIGRATE_DSN_SSM"}
	case direct != "":
		return direct, nil
	case ref == "":
		return "", &SafeError{Class: "config", Msg: "missing DB_MIGRATE_DSN (or DB_MIGRATE_DSN_SSM)"}
	}
	got, err := bootstrap.NewSecrets(ssm).Get(ctx, ref)
	if err != nil {
		return "", &SafeError{Class: "config", Msg: "DB_MIGRATE_DSN_SSM could not be read", Cause: err}
	}
	return got[ref], nil
}

// MigrateUp is the one function every non-CLI entrypoint calls: it resolves the DSN and release from the environment, runs migrate.Up
// (expand files, plus contract files behind their gate when contract is true) and turns a failure into a SafeError.
func MigrateUp(ctx context.Context, in Inputs, run MigrateRun, contract bool) ([]migrate.Record, error) {
	if run == nil {
		run = migrate.Up
	}
	dsn, err := MigrateDSN(ctx, in.Lookup, in.SSM)
	if err != nil {
		return nil, err
	}
	get := func(k string) string { v, _ := in.Lookup(k); return strings.TrimSpace(v) }
	recs, err := run(ctx, migrate.UpParams{DSN: dsn, Release: migrate.ReleaseFromEnv(get), Contract: contract})
	if err != nil {
		return recs, &SafeError{Class: "migrate", Msg: migrate.Reason(err), Cause: err}
	}
	return recs, nil
}

// MigrateOnBoot runs the expand migrations before the App is built when MIGRATE_ON_BOOT is explicitly true. Unset means off (the platform
// default of dev is applied by dq dev, which runs `dq migrate up` itself). A malformed value, a stage outside bootStages or any migration
// failure is an error: the process must not start on a schema it did not migrate. The returned Lookup hides the migration DSN, so the
// request-serving Plan never holds an owner credential.
func MigrateOnBoot(ctx context.Context, in Inputs, run MigrateRun) (bootstrap.Lookup, error) {
	hidden := func(k string) (string, bool) {
		if strings.HasPrefix(k, envMigrateDSN) {
			return "", false
		}
		return in.Lookup(k)
	}
	v, _ := in.Lookup(envOnBoot)
	v = strings.TrimSpace(v)
	if v == "" {
		return hidden, nil
	}
	on, err := strconv.ParseBool(v)
	if err != nil {
		return nil, &SafeError{Class: "config", Msg: "MIGRATE_ON_BOOT must be a boolean", Cause: err}
	}
	if !on {
		return hidden, nil
	}
	if stage, _ := in.Lookup("STAGE"); !bootStages[strings.TrimSpace(stage)] {
		return nil, &SafeError{Class: "config", Msg: "MIGRATE_ON_BOOT is only allowed for STAGE dev, local or test; deploys run the migrate custom resource"}
	}
	if _, err := MigrateUp(ctx, in, run, false); err != nil {
		return nil, err
	}
	return hidden, nil
}
