//go:build dbtest

package security

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// canonPredicate is the one tenant predicate the suite accepts as proven, as PostgreSQL prints it.
const canonPredicate = `(workspace_id = (NULLIF(current_setting('app.workspace_id'::text, true), ''::text))::uuid)`

var tenantish = regexp.MustCompile(`tenant|workspace|org|account|customer|company|team`)

const exemptColsSQL = `SELECT string_agg(a.attname::text || ':' || t.typname::text, ',' ORDER BY a.attname) FROM pg_attribute a
 JOIN pg_type t ON t.oid = a.atttypid WHERE a.attrelid = $1 AND a.attnum > 0 AND NOT a.attisdropped`

// exemptFailures audits what an exemption actually exempts: the columns must be exactly those reviewed, and none may look tenant-scoped.
// A changed exempt table fails until it is reviewed again; a reason in free text is never enough.
func exemptFailures(ctx context.Context, e env, tabs []table) (f []string) {
	for _, t := range tabs {
		if t.Tenant || !t.listable() || !reviewed("exempt", t.full(), exempt[t.full()]) {
			continue
		}
		var cols string
		if err := e.pool.QueryRow(ctx, exemptColsSQL, t.OID).Scan(&cols); err != nil {
			f = append(f, t.full()+": exempt column audit failed ("+state(err)+")")
			continue
		}
		if want := approvals["exempt:"+t.full()].cols; cols != want {
			f = append(f, fmt.Sprintf("%s: exempt columns changed since review: have %q, reviewed %q", t.full(), cols, want))
		}
		for _, c := range strings.Split(cols, ",") {
			name, _, _ := strings.Cut(c, ":")
			if m := tenantish.FindString(strings.ToLower(name)); m != "" && !reviewed("tenantishCol", t.full()+"|"+name, tenantishCol[t.full()+"|"+name]) {
				f = append(f, t.full()+": exempt relation has a tenant-looking column "+name+" ("+m+"): it must be isolated, not exempted")
			}
		}
	}
	return f
}
