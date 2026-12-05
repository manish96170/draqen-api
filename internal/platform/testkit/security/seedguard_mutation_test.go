//go:build dbtest

package security

import (
	"context"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func weaken(tbl string) string {
	return `DROP POLICY ws_isolation ON public.` + tbl + `; CREATE POLICY ws_isolation ON public.` + tbl + ` USING (` + using + `) WITH CHECK (true)`
}

// TestSeedGuardsFailOnMutations: each removal check of the U112 approvals is green on the real schema and red after one mutation of a scratch clone.
func TestSeedGuardsFailOnMutations(t *testing.T) {
	cases := []struct{ name, key, sql, want string }{
		{"entries policy without WITH CHECK", "seedPlan:public.glossary_entries", weaken("glossary_entries"), "child row alone"},
		{"versions policy without WITH CHECK", "seedPlan:public.managed_secret_versions", weaken("managed_secret_versions"), "child row alone"},
		{"secrets policy without WITH CHECK", "seedPlan:public.managed_secrets", weaken("managed_secrets"), "child row alone"},
		{"entries parent foreign key dropped", "seedPlan:public.glossary_entries", `ALTER TABLE public.glossary_entries DROP CONSTRAINT glossary_entries_workspace_id_glossary_id_fkey`, "is gone"},
		{"versions parent foreign key dropped", "seedPlan:public.managed_secret_versions", `ALTER TABLE public.managed_secret_versions DROP CONSTRAINT managed_secret_versions_workspace_id_secret_id_fkey`, "is gone"},
		{"current pointer dropped, next remains", "seedPlan:public.managed_secrets", `ALTER TABLE public.managed_secrets DROP CONSTRAINT fk_managed_secrets_current_version_id`, "current_version_id"},
		{"next pointer dropped, current remains", "seedPlan:public.managed_secrets", `ALTER TABLE public.managed_secrets DROP CONSTRAINT fk_managed_secrets_next_version_id`, "next_version_id"},
		{"current pointer weakened to the old key", "seedPlan:public.managed_secrets", `ALTER TABLE public.managed_secrets DROP CONSTRAINT fk_managed_secrets_current_version_id; ALTER TABLE public.managed_secrets ADD FOREIGN KEY (workspace_id, current_version_id) REFERENCES public.managed_secret_versions (workspace_id, id) DEFERRABLE INITIALLY DEFERRED`, "current_version_id"},
		{"glossary_entries partial INSERT grant alone", "seedPlan:public.glossary_entries", `REVOKE INSERT ON public.glossary_entries FROM draqen_app; GRANT INSERT (id) ON public.glossary_entries TO draqen_app`, "cannot distinguish RLS from privilege"},
		{"glossary_entries partial INSERT grant and weakened policy", "seedPlan:public.glossary_entries", `REVOKE INSERT ON public.glossary_entries FROM draqen_app; GRANT INSERT (id) ON public.glossary_entries TO draqen_app; ` + weaken("glossary_entries"), "cannot distinguish RLS from privilege"},
		{"managed_secret_versions partial INSERT grant alone", "seedPlan:public.managed_secret_versions", `REVOKE INSERT ON public.managed_secret_versions FROM draqen_app; GRANT INSERT (id) ON public.managed_secret_versions TO draqen_app`, "cannot distinguish RLS from privilege"},
		{"managed_secret_versions partial INSERT grant and weakened policy", "seedPlan:public.managed_secret_versions", `REVOKE INSERT ON public.managed_secret_versions FROM draqen_app; GRANT INSERT (id) ON public.managed_secret_versions TO draqen_app; ` + weaken("managed_secret_versions"), "cannot distinguish RLS from privilege"},
		{"managed_secrets partial INSERT grant alone", "seedPlan:public.managed_secrets", `REVOKE INSERT ON public.managed_secrets FROM draqen_app; GRANT INSERT (id) ON public.managed_secrets TO draqen_app`, "cannot distinguish RLS from privilege"},
		{"managed_secrets partial INSERT grant and weakened policy", "seedPlan:public.managed_secrets", `REVOKE INSERT ON public.managed_secrets FROM draqen_app; GRANT INSERT (id) ON public.managed_secrets TO draqen_app; ` + weaken("managed_secrets"), "cannot distinguish RLS from privilege"},
		{"vouchers TRIGGER", "exempt:public.vouchers", `GRANT TRIGGER ON public.vouchers TO draqen_app`, "TRIGGER"},
		{"vouchers REFERENCES", "exempt:public.vouchers", `GRANT REFERENCES ON public.vouchers TO draqen_app`, "REFERENCES"},
		{"vouchers TRUNCATE", "exempt:public.vouchers", `GRANT TRUNCATE ON public.vouchers TO draqen_app`, "gained"},
		{"vouchers one column", "exempt:public.vouchers", `GRANT SELECT (notes) ON public.vouchers TO draqen_app`, "notes:SELECT"},
		{"vouchers through PUBLIC", "exempt:public.vouchers", `GRANT SELECT ON public.vouchers TO PUBLIC`, "SELECT"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, e := newEnv(t, testkit.Options{})
			if err := e.owner(c.sql); err != nil {
				t.Fatalf("mutation did not apply: %v", err)
			}
			tabs, err := loadCatalog(context.Background(), e)
			if err != nil {
				t.Fatal(err)
			}
			err = approvals[c.key].removal(context.Background(), e, tabs)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("the check did not fail with %q: %v", c.want, err)
			}
		})
	}
}

func TestSeedGuardsGreenOnTheRealSchema(t *testing.T) {
	_, e := newEnv(t, testkit.Options{})
	tabs, err := loadCatalog(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"seedPlan:public.glossary_entries", "seedPlan:public.managed_secret_versions", "seedPlan:public.managed_secrets", "exempt:public.vouchers"} {
		if err := approvals[k].removal(context.Background(), e, tabs); err != nil {
			t.Errorf("%s: %v", k, err)
		}
	}
}
