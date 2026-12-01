//go:build dbtest

package security

import (
	"context"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// TestBehaviourCatchesMixedNullWithoutPolicyModel: even when a reviewer wrongly allow-lists the policy, the mixed-NULL layout (one
// nullable column NULL, the other filled) makes tenant B read tenant A's row, so the behavioural probe fails the run on its own.
func TestBehaviourCatchesMixedNullWithoutPolicyModel(t *testing.T) {
	_, e := newEnv(t, testkit.Options{})
	sql := secured("public.mixed_null", `, x text, y text`, `CREATE POLICY p ON public.mixed_null USING ((`+using+` OR (x IS NULL AND y IS NOT NULL)) AND `+isCtx+`) WITH CHECK (`+using+`);`)
	if err := e.owner(sql); err != nil {
		t.Fatal(err)
	}
	policyAllow["public.mixed_null|*"] = "test: bypass the policy model"
	approvals["policyAllow:public.mixed_null|*"] = approval{"test", "2099-01-01", "", stillHolds}
	defer delete(policyAllow, "public.mixed_null|*")
	defer delete(approvals, "policyAllow:public.mixed_null|*")
	r := runSuite(context.Background(), e)
	if !strings.Contains(strings.Join(r.fails, "\n"), "public.mixed_null: tenant B reads") {
		t.Fatalf("behaviour alone missed the mixed-NULL leak: %v", r.fails)
	}
}
