//go:build dbtest

package security

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func contractSQL(t *testing.T) string {
	t.Helper()
	sql, err := os.ReadFile(filepath.Join(repoRoot(), "db", "migrations", "platform", "20260101000640_system_buckets_drop.contract.sql"))
	if err != nil {
		t.Fatal(err)
	}
	return string(sql) + `;INSERT INTO platform.schema_migrations (module, version, name, phase, checksum, release, duration_ms) VALUES ('platform', 20260101000640, 'x', 'contract', 'x', '0.0.2', 0);`
}

// R3-02: after the recorded contract the policy name is forbidden whatever its roles, command or kind (a mixed-role or PUBLIC policy applies to the
// app role and used to skip the check; a restrictive one narrows nothing but is still a resurrected name).
func TestPolicyNameStaysForbiddenAfterTheContractForAnyRole(t *testing.T) {
	for name, create := range map[string]string{
		"app and system": `CREATE POLICY system_buckets ON public.rate_limit_buckets TO draqen_system, draqen_app USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid)`,
		"public":         `CREATE POLICY system_buckets ON public.rate_limit_buckets USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid)`,
		"restrictive":    `CREATE POLICY system_buckets ON public.rate_limit_buckets AS RESTRICTIVE TO draqen_app USING (false)`,
	} {
		t.Run(name, func(t *testing.T) {
			mustContain(t, staticMutated(t, contractSQL(t)+";"+create), "policy returned after the contract migration")
		})
	}
}

// R3-03: an owner step that cannot answer the phase question fails the catalogue load; only the deliberate sentinel means "recorded".
func TestUnknownContractPhaseFailsTheSuite(t *testing.T) {
	_, e := newEnv(t, testkit.Options{})
	for name, err := range map[string]error{"transport": errors.New("connection reset"), "permission": &pgconn.PgError{Code: "42501"}, "sql": &pgconn.PgError{Code: "42P01"}} {
		e.owner = func(string) error { return err }
		if _, lerr := loadCatalog(context.Background(), e); lerr == nil {
			t.Errorf("%s: an unreadable phase was taken as a phase", name)
		}
	}
	e.owner = func(string) error { return &pgconn.PgError{Code: phaseSentinel} }
	tabs, err := loadCatalog(context.Background(), e)
	if err != nil || len(tabs) == 0 || !tabs[0].Contracted {
		t.Fatalf("the sentinel means recorded: %v", err)
	}
}
