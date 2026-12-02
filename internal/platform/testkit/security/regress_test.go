//go:build dbtest

package security

import (
	"context"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

const (
	strict = ` ENABLE ROW LEVEL SECURITY; ALTER TABLE %s FORCE ROW LEVEL SECURITY; `
	idCols = ` (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), workspace_id uuid NOT NULL`
	isCtx  = `nullif(current_setting('app.workspace_id', true), '') IS NOT NULL`
)

func secured(name, extraCols, policies string) string {
	return `CREATE TABLE ` + name + idCols + extraCols + `); ALTER TABLE ` + name + strings.Replace(strict, "%s", name, 1) + policies
}

func pol(name, on string) string {
	return `CREATE POLICY ` + name + ` ON ` + on + ` USING (` + using + `) WITH CHECK (` + using + `);`
}

// TestSuiteCatchesInjectedLeaks: every case is a leak the review reproduced against an earlier suite that reported zero failures.
func TestSuiteCatchesInjectedLeaks(t *testing.T) {
	cases := []struct{ name, sql, want string }{
		{"B01 second seed rejected hides leak", `DROP POLICY ws_isolation ON public.workspace_sync; CREATE POLICY ws_isolation ON public.workspace_sync USING (` + using +
			` OR current_setting('app.workspace_id', true) = '` + wsB + `') WITH CHECK (` + using + ` AND workspace_id <> '` + wsB + `'::uuid)`, "workspace_sync: tenant B cannot insert its own row"},
		{"B02 dotted names collide", `CREATE SCHEMA review_ns; CREATE SCHEMA "review_ns.a"; GRANT USAGE ON SCHEMA review_ns, "review_ns.a" TO draqen_app; ` + secured(`review_ns."a.b"`, ``,
			`CREATE POLICY p ON review_ns."a.b" USING (`+using+` OR `+isCtx+`) WITH CHECK (`+using+`);`) + secured(`"review_ns.a".b`, ``, pol("p", `"review_ns.a".b`)),
			`review_ns."a.b": tenant B reads`},
		{"B03 nullable row leaks", secured("public.review_null", `, marker text DEFAULT 'ordinary'`,
			`CREATE POLICY p ON public.review_null USING ((`+using+` OR marker IS NULL) AND `+isCtx+`) WITH CHECK (`+using+`);`), "review_null: tenant B reads"},
		{"M01 cross-tenant FK", `CREATE TABLE public.review_parent` + idCols + `); ` + `CREATE TABLE public.review_child` + idCols + `, parent_id uuid REFERENCES public.review_parent(id));
ALTER TABLE public.review_parent` + strings.Replace(strict, "%s", "public.review_parent", 1) + `ALTER TABLE public.review_child` + strings.Replace(strict, "%s", "public.review_child", 1) +
			pol("p", "public.review_parent") + pol("p", "public.review_child"), "foreign key between tenant tables is not workspace-scoped"},
		{"M02 truncate granted", `GRANT TRUNCATE ON public.workspace_sync TO PUBLIC`, "workspace_sync: app role can TRUNCATE"},
		{"M03 definer function", `CREATE FUNCTION public.review_leak() RETURNS bigint LANGUAGE plpgsql SECURITY DEFINER AS $$ BEGIN RETURN 1; END $$`, "review_leak(): SECURITY DEFINER"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, e := newEnv(t, testkit.Options{})
			if err := e.owner(c.sql); err != nil {
				t.Fatalf("inject: %v", err)
			}
			r := runSuite(context.Background(), e)
			for _, f := range r.fails {
				if strings.Contains(f, c.want) {
					return
				}
			}
			t.Fatalf("suite did not report %q; %s; failures: %v", c.want, r, r.fails)
		})
	}
}

// TestSuiteAcceptsCommandSpecificPolicies: PostgreSQL allows separate SELECT, INSERT, UPDATE and DELETE policies; they are secure and pass.
func TestSuiteAcceptsCommandSpecificPolicies(t *testing.T) {
	_, e := newEnv(t, testkit.Options{})
	sql := `CREATE SCHEMA review_schema; GRANT USAGE ON SCHEMA review_schema TO draqen_app; ` + secured("review_schema.secure", ``, `CREATE POLICY s ON review_schema.secure FOR SELECT USING (`+using+`);
CREATE POLICY i ON review_schema.secure FOR INSERT WITH CHECK (`+using+`);
CREATE POLICY u ON review_schema.secure FOR UPDATE USING (`+using+`) WITH CHECK (`+using+`);
CREATE POLICY d ON review_schema.secure FOR DELETE USING (`+using+`)`)
	if err := e.owner(sql); err != nil {
		t.Fatal(err)
	}
	if r := runSuite(context.Background(), e); len(r.fails) > 0 {
		t.Errorf("suite rejected secure command-specific policies: %v", r.fails)
	}
}

func TestListsNeedReasons(t *testing.T) {
	exempt["public.review_blank"] = " "
	deferred["public.review_deferred"] = "later"
	defer delete(exempt, "public.review_blank")
	defer delete(deferred, "public.review_deferred")
	_, e := newEnv(t, testkit.Options{})
	tabs, err := loadCatalog(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	f := strings.Join(listFailures(context.Background(), e, tabs), "\n")
	for _, want := range []string{"exempt entry public.review_blank has no reason", "deferred entry public.review_deferred"} {
		if !strings.Contains(f, want) {
			t.Errorf("missing %q in %q", want, f)
		}
	}
}
