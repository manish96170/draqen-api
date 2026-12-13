//go:build dbtest

package roles

import (
	"strings"
	"testing"
)

// F14-44 follow-up: sla_pause_rules.status_id, issue_sla_pauses.status_id and intake_sources.initial_status_id are validated, tenant bound keys to statuses (NO ACTION); null stays allowed.
func TestF14StatusForeignKeys(t *testing.T) {
	e := setup(t)
	e.f14Fixture(t)
	su := e.conn(t, "postgres", "draqen")
	for _, k := range []string{"sla_pause_rules.fk_sla_pause_rules_status_id", "issue_sla_pauses.fk_issue_sla_pauses_status_id", "intake_sources.fk_intake_sources_initial_status_id"} {
		p := strings.SplitN(k, ".", 2)
		tb, c := p[0], p[1]
		if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = $1::regclass AND conname = $2 AND contype = 'f' AND convalidated AND confrelid = 'statuses'::regclass
		  AND confdeltype = 'a' AND array_length(conkey, 1) = 2`, tb, c); len(n) != 1 {
			t.Errorf("%s is missing, not validated, not composite or not NO ACTION", k)
		}
	}
	w := "'" + wsA.String() + "'"
	rule := func(status string) string {
		return `INSERT INTO sla_pause_rules (id, workspace_id, scope, kind, status_id, reason_key) VALUES (gen_random_uuid(), ` + w + `, 'workspace', 'status', ` + status + `, 'custom')`
	}
	pause := func(status string) string {
		return `INSERT INTO issue_sla_pauses (id, workspace_id, issue_sla_id, issue_id, paused_at, reason_key, status_id) VALUES (gen_random_uuid(), ` + w + `, ` + wq("isla") + `, ` + wq("is1") + `, now(), 'manual', ` + status + `)`
	}
	source := func(name, status string) string {
		return `INSERT INTO intake_sources (id, workspace_id, kind, name, team_id, initial_status_id) VALUES (gen_random_uuid(), ` + w + `, 'email', '` + name + `', ` + wq("t1") + `, ` + status + `)`
	}
	runIdTries(t, su, []idTry{
		{"rule on a status of another workspace", rule(wsB_("st1")), "23503"},
		{"rule on an unknown status", rule("gen_random_uuid()"), "23503"},
		{"pause on a status of another workspace", pause(wsB_("st1")), "23503"},
		{"pause on an unknown status", pause("gen_random_uuid()"), "23503"},
		{"source on a status of another workspace", source("S1", wsB_("st1")), "23503"},
		{"source on an unknown status", source("S2", "gen_random_uuid()"), "23503"},
		{"rule on a status of the workspace", rule(wq("st1")), ""},
		{"pause on a status of the workspace", pause(wq("st1")), ""},
		{"close the pause", `UPDATE issue_sla_pauses SET resumed_at = now() + interval '1 second'`, ""},
		{"pause without a status", pause("NULL"), ""},
		{"source on a status of the workspace", source("S3", wq("st1")), ""},
		{"source without a status", source("S4", "NULL"), ""},
		{"a referenced status cannot be deleted", `DELETE FROM statuses WHERE id = ` + wq("st1"), "23503"},
	})
}
