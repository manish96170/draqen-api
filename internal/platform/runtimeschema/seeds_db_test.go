package runtimeschema

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func count(t *testing.T, d *testkit.TestDB, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := d.Pool().QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The production seeds (20260101000310_platform_seeds.sql) must be in the template database the tests clone: no test prerequisite is invented.
func TestSeedsMakeEveryDocumentedKindEnqueueable(t *testing.T) {
	d := testkit.NewDB(t)
	if n := count(t, d, `SELECT count(*) FROM job_kinds WHERE key IN ('event.dispatch', 'system.outbox_sweep', 'system.republish_jobs', 'system.purge_jobs', 'identity.purge_workspace')`); n != 5 {
		t.Fatalf("platform job kinds seeded: %d of 5", n)
	}
	if n := count(t, d, `SELECT count(*) FROM job_kinds`); n < 240 {
		t.Fatalf("only %d job kinds seeded; jobs-and-schedulers.md lists more than 240", n)
	}
	d.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+wsA.String()+`', true);
INSERT INTO jobs (id, workspace_id, queue, kind) SELECT gen_random_uuid(), '`+wsA.String()+`', queue, key FROM job_kinds`)
	if n := count(t, d, `SELECT count(*) FROM job_kinds WHERE queue NOT IN ('events-webhooks', 'events-notifications', 'notify-email', 'notify-slack', 'notify-teams', 'notify-push',
 'events-rules', 'events-sla', 'events-analytics', 'events-sync', 'events-index', 'events-rollups', 'events-views', 'events-publish', 'events-config', 'events-audit-siem',
 'jobs-import', 'jobs-export', 'jobs-reports', 'jobs-bulk', 'jobs-translate', 'jobs-index', 'jobs-maintenance')`); n != 0 {
		t.Fatalf("%d job kinds name an unknown queue", n)
	}
}

func TestSeedsCompletePlanMatrixAndFeaturesDefaultOff(t *testing.T) {
	d := testkit.NewDB(t)
	feat := count(t, d, `SELECT count(*) FROM feature_registry`)
	if feat < 95 {
		t.Fatalf("%d feature_registry rows, the merged permission catalogue alone names 95 entitlement keys", feat)
	}
	if n := count(t, d, `SELECT count(*) FROM plan_entitlements`); n != feat*5 {
		t.Errorf("plan_entitlements has %d rows, want one per plan x key = %d", n, feat*5)
	}
	if n := count(t, d, `SELECT count(*) FROM feature_registry WHERE kind = 'boolean' AND default_value <> 'false'::jsonb`); n != 0 {
		t.Errorf("%d boolean features default on", n)
	}
	for plan, want := range map[string]bool{"free": false, "plus": true} {
		var v bool
		if err := d.Pool().QueryRow(context.Background(), `SELECT value::text = 'true' FROM plan_entitlements WHERE plan_key = $1 AND feature_key = 'archive_tiering'`, plan).Scan(&v); err != nil || v != want {
			t.Errorf("archive_tiering on %s = %v (err %v), docs/16 says Plus and above", plan, v, err)
		}
	}
	if n := count(t, d, `SELECT count(*) FROM feature_flags_effective`); n != 0 {
		t.Errorf("%d feature_flags rows seeded; an absent flag is off", n)
	}
	d.OwnerExec(t, `DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM instance_config WHERE is_secret OR value_enc IS NOT NULL) THEN RAISE EXCEPTION 'secret instance_config row seeded in SQL'; END IF;
 IF (SELECT count(*) FROM instance_config) < 10 THEN RAISE EXCEPTION 'instance_config seeds missing'; END IF;
 IF (SELECT value FROM instance_config WHERE key = 'limits.max_upload_bytes') <> '104857600'::jsonb THEN RAISE EXCEPTION 'upload cap seed wrong'; END IF;
END $$`)
}

// Running the seed file again must change nothing (ON CONFLICT DO NOTHING, no operator edit overwritten).
func TestSeedFileIsIdempotentAndKeepsOperatorChanges(t *testing.T) {
	d := testkit.NewDB(t)
	b, err := os.ReadFile("../../../db/migrations/platform/20260101000310_platform_seeds.sql")
	if err != nil {
		t.Fatal(err)
	}
	up := strings.SplitN(strings.SplitN(string(b), "-- +goose Up", 2)[1], "-- +goose Down", 2)[0]
	before := count(t, d, `SELECT count(*) FROM job_kinds`) + count(t, d, `SELECT count(*) FROM plan_entitlements`)
	d.OwnerExec(t, `UPDATE instance_config SET value = '1'::jsonb WHERE key = 'limits.max_chain_depth_cap'; UPDATE job_kinds SET enabled = false WHERE key = 'event.dispatch'`)
	d.OwnerExec(t, up)
	after := count(t, d, `SELECT count(*) FROM job_kinds`) + count(t, d, `SELECT count(*) FROM plan_entitlements`)
	if before != after {
		t.Errorf("rerun changed row counts %d -> %d", before, after)
	}
	if n := count(t, d, `SELECT count(*) FROM job_kinds WHERE key = 'event.dispatch' AND NOT enabled`); n != 1 {
		t.Errorf("rerun overwrote an operator change on job_kinds")
	}
	d.OwnerExec(t, `DO $$ BEGIN IF (SELECT value FROM instance_config WHERE key = 'limits.max_chain_depth_cap') <> '1'::jsonb THEN RAISE EXCEPTION 'operator value overwritten'; END IF; END $$`)
}

// M04: the hour boundary is UTC, whatever the session time zone is.
func TestApiUsageHourlyBoundaryIsUTCInAnyTimeZone(t *testing.T) {
	d := testkit.NewDB(t)
	ins := `INSERT INTO api_usage_hourly (workspace_id, hour, credential_kind, credential_id, endpoint) VALUES ('` + wsA.String() + `', '%s', 'api_key', gen_random_uuid(), 'e')`
	for _, tz := range []string{"UTC", "Asia/Kolkata", "America/St_Johns", "Australia/Lord_Howe", "Europe/Berlin"} {
		for _, h := range []string{"2026-11-24 10:00:00+00", "2026-03-29 01:00:00+00", "2026-10-25 01:00:00+00"} {
			d.OwnerExec(t, `SET LOCAL TIME ZONE '`+tz+`'; SELECT set_config('app.workspace_id', '`+wsA.String()+`', true); `+strings.Replace(ins, "%s", h, 1))
		}
		bad := strings.Replace(ins, "%s", "2026-11-24 10:30:00+00", 1)
		d.OwnerExec(t, `SET LOCAL TIME ZONE '`+tz+`'; SELECT set_config('app.workspace_id', '`+wsA.String()+`', true);
DO $$ BEGIN `+bad+`; RAISE EXCEPTION 'half hour accepted'; EXCEPTION WHEN check_violation THEN NULL; END $$`)
	}
}
