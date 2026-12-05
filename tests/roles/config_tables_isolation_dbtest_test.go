//go:build dbtest

package roles

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// F00-U105: tenant isolation of the three tables on the real roles, the grant list, the updated_at trigger and the second apply.
func TestConfigTablesIsolation(t *testing.T) {
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	u := uuid.New()
	for _, ws := range []uuid.UUID{wsA, wsB} {
		for _, q := range []string{insEpoch, insVersion} {
			var err error
			if q == insEpoch {
				_, err = su.Exec(context.Background(), q, ws)
			} else {
				_, err = su.Exec(context.Background(), q, ws, "fields", nil, 1, "publish")
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		if _, err := su.Exec(context.Background(), insDraft, ws, "fields", nil, "open", u); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range []string{"config_epochs", "config_drafts", "config_versions"} {
		for _, c := range []struct {
			role, state string
			want        int
		}{{"draqen_app", wsA.String(), 1}, {"draqen_app", wsB.String(), 1}, {"draqen_app", "", 0}, {"draqen_app", "empty", 0}} {
			tx, done := inRole(e, t, c.role, c.state)
			var n int
			if err := tx.QueryRow(context.Background(), `SELECT count(*) FROM `+rel).Scan(&n); err != nil || n != c.want {
				t.Errorf("%s as %s in %q sees %d rows (%v), want %d", rel, c.role, c.state, n, err, c.want)
			}
			done()
		}
		for _, r := range []string{"draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting"} {
			tx, done := inRole(e, t, r, wsA.String())
			if _, st := try(tx, `SELECT count(*) FROM `+rel); st != "42501" {
				t.Errorf("%s reads %s: state %q, want 42501", r, rel, st)
			}
			done()
		}
		if got := scalarOf(e, t, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass`, rel); got != "truetrue" {
			t.Errorf("%s row level security: %s", rel, got)
		}
		if got := scalarOf(e, t, `SELECT string_agg(policyname || ':' || cmd || ':' || permissive || ':' || qual || ':' || with_check, '|') FROM pg_policies WHERE tablename = $1`, rel); got != "ws_isolation:ALL:PERMISSIVE:"+canon+":"+canon {
			t.Errorf("%s policy: %s", rel, got)
		}
	}
	// the trigger sets updated_at on every update; the app role cannot write it by hand into the past
	tx, done := inRole(e, t, "draqen_app", wsA.String())
	defer done()
	var before, after time.Time
	_ = tx.QueryRow(context.Background(), `SELECT updated_at FROM config_epochs`).Scan(&before)
	_, _ = tx.Exec(context.Background(), `SELECT pg_sleep(0.01)`)
	if err := tx.QueryRow(context.Background(), `UPDATE config_epochs SET updated_at = '2000-01-01', roles_epoch = roles_epoch + 1 RETURNING updated_at`).Scan(&after); err != nil || !after.After(before) {
		t.Errorf("updated_at after an update: %v (before %v, after %v)", err, before, after)
	}
	timestampColumns(t, e)
	if n := e.migrateUp(t); n != 0 {
		t.Errorf("second apply ran %d files", n)
	}
}

func timestampColumns(t *testing.T, e *env) {
	for q, want := range map[string]string{
		`SELECT count(*)::text FROM information_schema.columns WHERE table_name IN ('config_drafts', 'config_versions') AND column_name = 'created_at' AND is_nullable = 'NO' AND column_default LIKE 'now()%'`: "2",
		`SELECT count(*)::text FROM information_schema.columns WHERE table_name = 'config_versions' AND column_name = 'updated_at'`:                                                                             "0",
		`SELECT count(*)::text FROM information_schema.columns WHERE table_name = 'config_epochs' AND column_name = 'created_at'`:                                                                               "0",
	} {
		if got := scalarOf(e, t, q); got != want {
			t.Errorf("%s: got %s, want %s", q, got, want)
		}
	}
}
