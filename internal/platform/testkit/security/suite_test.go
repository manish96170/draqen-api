//go:build dbtest

package security

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// report is the result of one suite run: the failures and what was covered, by kind (the counts are printed and asserted non-zero).
type report struct {
	fails                                     []string
	tenant, partitions, behaviour, denied     int
	exempted, deferredN, relations, inventory int
}

// runSuite is the whole isolation suite over one environment. It returns failures instead of failing a test, so the self-tests can
// assert that an injected bug or a privileged role makes it fail.
func runSuite(ctx context.Context, e env) report {
	var r report
	r.fails = append(r.fails, listFailures()...)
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
	byOID := map[uint32]table{}
	for _, t := range tabs {
		byOID[t.OID] = t
	}
	for _, t := range tabs {
		switch {
		case !t.Tenant:
			if !t.listable() || !reviewed(exempt, t.full()) {
				r.fails = append(r.fails, t.full()+": relation has no workspace_id and is not listed in exempt with a reason")
			}
			r.exempted++
			continue
		case t.listable() && exempt[t.full()] != "":
			r.fails = append(r.fails, t.full()+": listed as exempt but has a workspace_id column")
		}
		r.tenant++
		if t.Part {
			r.partitions++
		}
		r.fails = append(r.fails, t.structure()...)
		if p, ok := byOID[t.ParentOID]; ok && t.Part && (p.Ins != t.Ins || p.Upd != t.Upd || p.Del != t.Del || p.Trunc != t.Trunc) {
			r.fails = append(r.fails, t.full()+": app privileges differ from the parent "+p.full())
		}
		if t.listable() && deferred[t.full()] != "" {
			r.deferredN++
			continue
		}
		res := probe(ctx, e, t)
		r.fails = append(r.fails, res.fails...)
		switch {
		case len(res.fails) > 0:
		case res.denied:
			r.denied++
		default:
			r.behaviour++
		}
	}
	r.fails = append(r.fails, extraFailures(ctx, e, tabs)...)
	if r.tenant == 0 {
		r.fails = append(r.fails, "no tenant table found: a vacuous run fails")
	}
	return r
}

// extraFailures: the foreign key and the definer, view and foreign table inventories; a failed read is itself a failure.
func extraFailures(ctx context.Context, e env, tabs []table) (f []string) {
	more, err := fkFailures(ctx, e, tabs)
	f = append(f, more...)
	if err != nil {
		f = append(f, err.Error())
	}
	inv, err := inventoryFailures(ctx, e)
	f = append(f, inv...)
	if err != nil {
		f = append(f, err.Error())
	}
	return f
}

func (r report) String() string {
	return fmt.Sprintf("tenant tables %d (partitions %d): fully behaviour-tested %d, default-denied %d, deferred %d; exempt %d, relations %d, failures %d",
		r.tenant, r.partitions, r.behaviour, r.denied, r.deferredN, r.exempted, r.relations, len(r.fails))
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
