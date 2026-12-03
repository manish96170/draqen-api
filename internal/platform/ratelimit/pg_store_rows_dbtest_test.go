//go:build dbtest

package ratelimit_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

// usageRows reads api_usage_hourly as the superuser (RLS does not apply to it); hours come back in UTC.
func usageRows(t testing.TB, e env) (out []ratelimit.UsageRow) {
	t.Helper()
	rows, err := e.admin.Query(bg, `SELECT workspace_id, hour, credential_kind, credential_id, coalesce(user_id, '00000000-0000-0000-0000-000000000000'),
 endpoint, requests, cost, max_cost, throttled, errors FROM api_usage_hourly ORDER BY workspace_id, hour, endpoint`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var r ratelimit.UsageRow
		var req, mc, th, er int32
		var u uuid.UUID
		if err := rows.Scan(&r.Workspace, &r.Hour, &r.CredKind, &r.CredID, &u, &r.Endpoint, &req, &r.Cost, &mc, &th, &er); err != nil {
			t.Fatal(err)
		}
		r.UserID, r.Hour, r.Requests, r.MaxCost, r.Throttled, r.Errors = u, r.Hour.UTC(), int64(req), int64(mc), int64(th), int64(er)
		out = append(out, r)
	}
	return out
}
