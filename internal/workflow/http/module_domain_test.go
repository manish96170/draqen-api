package workflowhttp_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	workflowhttp "github.com/manish96170/draqen-api/internal/workflow/http"
)

// ConfigDomains runs before Register, while app.Config is nil: it must build the domain "workflow" from what boot wired before the config step.
func TestConfigDomainsDeclaresTheWorkflowDomain(t *testing.T) {
	app := &bootstrap.App{Entitlements: &testkit.Entitlements{}}
	doms, err := workflowhttp.LifecycleModule{}.ConfigDomains(app)
	if err != nil || len(doms) != 1 || doms[0].Name() != "workflow" || doms[0].EntitlementKey() != "draft_publish" {
		t.Fatalf("domains %v err %v", doms, err)
	}
	if _, err = (workflowhttp.LifecycleModule{}).ConfigDomains(&bootstrap.App{}); err == nil {
		t.Fatal("a missing entitlements service must fail at boot, not at publish")
	}
}
