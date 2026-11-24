package runtimeschema

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// appMatrix is what the real draqen_app may do on the runtime relations (data-model 06: 9.1 jobs INSERT + history SELECT, 9.8 INST-RO, 9.9 and 13.8
// SYS-ONLY, 13.4/13.5/13.9 tenant SELECT with writes reserved, 17.1 flags only through the view feature_flags_effective, 17.2 secrets and config
// behind instance_config_public). jobs UPDATE is column-limited to the lifecycle columns (queue.RoleContract). The real grants are U58's migration;
// tests/roles holds the full matrix.
var appMatrix = map[string]string{
	"job_kinds": "S", "plans": "S", "feature_registry": "S", "plan_entitlements": "S", "workspace_plans": "S", "workspace_entitlement_overrides": "S",
	"rate_limit_overrides": "S", "feature_flags": "", "jobs": "SIU", "idempotency_keys": "SIUD", "usage_counters": "SIUD", "api_usage_hourly": "SIUD",
	"instance_config": "", "daily_job_runs": "", "rate_limit_buckets": "",
}

func TestAppRolePrivilegesFollowTheMatrix(t *testing.T) {
	d := testkit.NewDB(t)
	ctx := context.Background()
	if len(appMatrix) != len(instanceTables)+len(tenantTables) {
		t.Fatalf("matrix covers %d relations, migration creates %d", len(appMatrix), len(instanceTables)+len(tenantTables))
	}
	verbs := map[byte][2]string{'S': {"SELECT", ""}, 'I': {"INSERT", ""}, 'U': {"UPDATE", ""}, 'D': {"DELETE", ""}}
	for tb, want := range appMatrix {
		for v, name := range verbs {
			var all, any bool
			q := `SELECT has_table_privilege('draqen_app', $1, $2),
 (SELECT bool_or(has_column_privilege('draqen_app', $1, attname, $2)) FROM pg_attribute WHERE attrelid = $1::regclass AND attnum > 0 AND NOT attisdropped)`
			if v == 'D' {
				q = `SELECT has_table_privilege('draqen_app', $1, $2), has_table_privilege('draqen_app', $1, $2)`
			}
			if err := d.Pool().QueryRow(ctx, q, tb, name[0]).Scan(&all, &any); err != nil {
				t.Fatal(err)
			}
			expect := false
			for i := range want {
				expect = expect || want[i] == v
			}
			if (all || any) != expect {
				t.Errorf("%s %s: draqen_app has it=%v, matrix says %v", tb, name[0], all || any, expect)
			}
		}
	}
	for _, c := range []struct{ tb, col, verb string }{{"instance_config", "value_enc", "SELECT"}, {"rate_limit_buckets", "level", "INSERT"}, {"plans", "rank", "UPDATE"}} {
		var ok bool
		if err := d.Pool().QueryRow(ctx, `SELECT has_column_privilege('draqen_app', $1, $2, $3)`, c.tb, c.col, c.verb).Scan(&ok); err != nil || ok {
			t.Errorf("%s.%s %s must be denied to draqen_app (err %v)", c.tb, c.col, c.verb, err)
		}
	}
}
