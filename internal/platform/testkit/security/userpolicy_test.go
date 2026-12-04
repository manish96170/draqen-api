//go:build dbtest

package security

import (
	"strings"
	"testing"
)

// U65-2: the suite acts for one member, so a missing per-user policy leaves every generic probe green. Self-test: dropping or weakening user_only on a
// fresh clone must make the suite itself fail, and the unmodified clone must stay green.
func TestSuiteFailsWithoutThePerUserPolicy(t *testing.T) {
	for name, sql := range map[string]string{
		"dropped":  `DROP POLICY user_only ON public.user_cursors`,
		"weakened": `ALTER POLICY user_only ON public.user_cursors USING (true) WITH CHECK (true)`,
		"permissive": `DROP POLICY user_only ON public.user_cursors; CREATE POLICY user_only ON public.user_cursors AS PERMISSIVE FOR ALL TO draqen_app, draqen_worker ` +
			`USING (user_id = nullif(current_setting('app.user_id', true), '')::uuid) WITH CHECK (user_id = nullif(current_setting('app.user_id', true), '')::uuid)`,
		"app role left out": `DROP POLICY user_only ON public.user_cursors; CREATE POLICY user_only ON public.user_cursors AS RESTRICTIVE FOR ALL TO draqen_worker ` +
			`USING (user_id = nullif(current_setting('app.user_id', true), '')::uuid) WITH CHECK (user_id = nullif(current_setting('app.user_id', true), '')::uuid)`,
	} {
		if r := mutated(t, sql); len(r.fails) == 0 {
			t.Errorf("%s: the suite accepted the changed per-user policy", name)
		} else if !strings.Contains(strings.Join(r.fails, "\n"), "user_cursors") {
			t.Errorf("%s: failures do not name user_cursors: %v", name, r.fails)
		}
	}
	if r := mutated(t, ""); len(r.fails) != 0 {
		t.Fatalf("the unmodified schema fails: %v", r.fails)
	}
}
