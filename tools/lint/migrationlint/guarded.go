package main

import (
	"regexp"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// guardedGrant is the one DO block a migration may contain: a GRANT SELECT on one table to a login role of a cluster-level role script, skipped
// when that role does not exist (roles are cluster objects, a database may be migrated before the role script ran). Any other DO block is refused.
var guardedGrant = regexp.MustCompile(`^begin if exists \(select 1 from pg_roles where rolname = '(draqen_[a-z_]+)'\) then grant select on ([a-z_]+) to (draqen_[a-z_]+); end if; end$`)

func classifyDo(t []sqlscan.Token) (Info, bool) {
	if len(t) != 2 || t[1].Kind != sqlscan.Dollar {
		return Info{}, false
	}
	m := guardedGrant.FindStringSubmatch(strings.ToLower(strings.Join(strings.Fields(t[1].Text), " ")))
	if m == nil || m[1] != m[3] {
		return Info{}, false
	}
	return Info{Kind: "guarded_grant", Table: m[2]}, true
}
