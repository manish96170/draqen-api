//go:build dbtest

package roles

import (
	"context"
	"os"
	"strings"
	"testing"
)

// docsCollabRow extracts the docs.collab VALUES row of the platform seed and the one of the fix migration, as SQL text.
func docsCollabRow(t *testing.T, file string) string {
	t.Helper()
	b, err := os.ReadFile(root + "/db/migrations/platform/" + file)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "  ('docs.collab',") {
			return strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(l), ","), ")")
		}
	}
	t.Fatalf("%s: no docs.collab row", file)
	return ""
}

// The fix migration's INSERT row equals the seed row except lock_mode and licensable (text level), and its fallback path
// (the row deleted, the file run directly) yields a row equal to the seed's in every other column.
func TestDocsCollabFixRowEqualsTheSeedRow(t *testing.T) {
	seed := docsCollabRow(t, "20260101000310_platform_seeds.sql")
	fix := docsCollabRow(t, "20261215020200_docs_collab_registry_fix.sql")
	want := strings.Replace(seed, "'write_block'", "'hide'", 1) + ", true"
	if fix != want {
		t.Fatalf("fix row differs from the seed row\nfix:  %s\nwant: %s", fix, want)
	}
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	ctx := context.Background()
	const cols = `to_jsonb(r) - 'lock_mode' - 'licensable'`
	var before string
	if err := su.QueryRow(ctx, `SELECT (`+cols+`)::text FROM feature_registry r WHERE key = 'docs.collab'`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	sql, err := os.ReadFile(root + "/db/migrations/platform/20261215020200_docs_collab_registry_fix.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := su.Exec(ctx, `DELETE FROM plan_entitlements WHERE feature_key = 'docs.collab'; DELETE FROM feature_registry WHERE key = 'docs.collab'`); err != nil {
		t.Fatal(err)
	}
	if _, err := su.Exec(ctx, string(sql)); err != nil {
		t.Fatal(err)
	}
	var after string
	if err := su.QueryRow(ctx, `SELECT (`+cols+`)::text FROM feature_registry r WHERE key = 'docs.collab'`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Errorf("fallback row differs from the migrated row\nafter:  %s\nbefore: %s", after, before)
	}
	if got := column(t, e, regRow("docs.collab")); got[0] != "hidetrue" {
		t.Errorf("fallback target values %v", got)
	}
}
