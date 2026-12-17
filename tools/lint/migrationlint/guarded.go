package main

import (
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// guardedGrant is the one DO block a migration may contain, exactly this statement (F25-instance-role): the console role draqen_instance gets SELECT on
// instance_health_state, skipped when the cluster-level role does not exist yet. Any other DO block, and any variation of this one, is refused.
const guardedGrant = "begin if exists (select 1 from pg_roles where rolname = 'draqen_instance') then grant select on instance_health_state to draqen_instance; end if; end"

func classifyDo(t []sqlscan.Token) (Info, bool) {
	if len(t) != 2 || t[1].Kind != sqlscan.Dollar || strings.ToLower(strings.Join(strings.Fields(t[1].Text), " ")) != guardedGrant {
		return Info{}, false
	}
	return Info{Kind: "guarded_grant", Table: "instance_health_state"}, true
}
