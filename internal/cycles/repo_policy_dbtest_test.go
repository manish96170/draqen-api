//go:build dbtest

package cycles_test

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestWorkspaceTimezoneReadsTheRegionalRow(t *testing.T) {
	r := newRig(t, "m")
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		if tz, err := r.store.WorkspaceTimezone(ctx, q, r.ws); err != nil || tz != "UTC" {
			t.Fatalf("no row: %q %v", tz, err)
		}
		return nil
	})
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+r.ws.String()+"', false); INSERT INTO workspace_languages (workspace_id, language_code, sort_key) VALUES ('"+r.ws.String()+"', 'en', 'a'); INSERT INTO workspace_regional (workspace_id, timezone) VALUES ('"+r.ws.String()+"', 'Asia/Kolkata')")
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		if tz, err := r.store.WorkspaceTimezone(ctx, q, r.ws); err != nil || tz != "Asia/Kolkata" {
			t.Fatalf("row: %q %v", tz, err)
		}
		return nil
	})
}
