//go:build dbtest

package security

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// report is the result of one suite run: the failures and what was covered (the counts are printed and asserted non-zero).
type report struct {
	fails                          []string
	tenant, partitions, behaviour  int
	exempted, deferredN, relations int
}

// runSuite is the whole isolation suite over one environment. It returns failures instead of failing a test, so the self-tests can
// assert that an injected bug or a privileged role makes it fail.
func runSuite(ctx context.Context, e env) report {
	var r report
	if e.checkRole {
		if err := testkit.CheckAppRole(ctx, e.pool); err != nil {
			r.fails = append(r.fails, "the suite is not running as the plain draqen_app role: "+err.Error())
		}
	}
	tabs, err := loadCatalog(ctx, e)
	if err != nil {
		r.fails = append(r.fails, err.Error())
		return r
	}
	r.relations = len(tabs)
	for _, t := range tabs {
		switch {
		case !t.Tenant:
			if _, ok := exempt[t.full()]; !ok {
				r.fails = append(r.fails, t.full()+": relation has no workspace_id and is not listed in exempt with a reason")
			}
			r.exempted++
			continue
		case exempt[t.full()] != "":
			r.fails = append(r.fails, t.full()+": listed as exempt but has a workspace_id column")
		}
		r.tenant++
		if t.Part {
			r.partitions++
		}
		r.fails = append(r.fails, t.structure()...)
		if why := deferred[t.full()]; why != "" {
			r.deferredN++
			continue
		}
		before := len(r.fails)
		r.fails = append(r.fails, probe(ctx, e, t)...)
		if len(r.fails) == before {
			r.behaviour++
		}
	}
	if r.tenant == 0 {
		r.fails = append(r.fails, "no tenant table found: a vacuous run fails")
	}
	return r
}

func (r report) String() string {
	return fmt.Sprintf("tenant tables %d (partitions %d), behaviour-clean %d, deferred %d, exempt %d, relations %d, failures %d",
		r.tenant, r.partitions, r.behaviour, r.deferredN, r.exempted, r.relations, len(r.fails))
}

func TestIsolationSuiteOnMigratedSchema(t *testing.T) {
	d, e := newEnv(t, testkit.Options{})
	_ = d
	r := runSuite(context.Background(), e)
	t.Logf("covered: %s", r)
	for _, f := range r.fails {
		t.Error(f)
	}
	if r.tenant < 6+5 || r.partitions < 50 {
		t.Fatalf("suspiciously small coverage (vacuous run): %s", r)
	}
	var floor []string
	for _, want := range []string{"workspace_sync", "outbox", "change_log", "consumer_inbox", "audit_log", "audit_payloads"} {
		var n int
		if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_class WHERE relname = $1 AND relrowsecurity AND relforcerowsecurity`, want).Scan(&n); err != nil || n != 1 {
			floor = append(floor, want)
		}
	}
	if len(floor) > 0 {
		t.Fatalf("expected platform tenant tables are missing or not forced: %s", strings.Join(floor, ", "))
	}
}
