//go:build dbtest

package security

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// report is the result of one suite run: the failures and what was covered, by kind. The counts are what ran, not what was attempted.
type report struct {
	fails                                         []string
	tenant, partitions, behaviour, denied         int
	gaps, routed, direct, noSelect                int
	exempted, deferredN, relations, tried, seeded int
	ops                                           map[string]int
}

func (r *report) add(res probeResult) {
	r.fails = append(r.fails, res.fails...)
	r.tried, r.seeded = r.tried+res.tried, r.seeded+res.ok
	r.routed, r.direct, r.noSelect = r.routed+res.routed, r.direct+res.kidsDirect, r.noSelect+res.kidsNoSelect
	for op := range res.ops {
		r.ops[op]++
	}
	switch {
	case len(res.fails) > 0:
	case res.denied:
		r.denied++
	case res.tried != res.ok:
		r.gaps++
	default:
		r.behaviour++
	}
}

// runSuite is the whole isolation suite over one environment. It returns failures instead of failing a test, so the self-tests can
// assert that an injected bug or a privileged role makes it fail.
func runSuite(ctx context.Context, e env) report {
	r := report{ops: map[string]int{}}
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
	byOID, kids := map[uint32]table{}, map[uint32][]table{}
	for _, t := range tabs {
		byOID[t.OID] = t
		if t.Part {
			kids[t.ParentOID] = append(kids[t.ParentOID], t)
		}
	}
	for _, t := range tabs {
		switch {
		case !t.Tenant:
			if !t.listable() || !reviewed("exempt", exempt, t.full()) {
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
		if p, ok := byOID[t.ParentOID]; ok && t.Part && (p.Ins != t.Ins || p.Upd != t.Upd || p.Del != t.Del || p.Trunc != t.Trunc || p.Sel != t.Sel) {
			r.fails = append(r.fails, t.full()+": app privileges differ from the parent "+p.full())
		}
		if t.listable() && deferred[t.full()] != "" {
			r.deferredN++
			continue
		}
		r.add(probe(ctx, e, t, kids[t.OID]))
	}
	r.fails = append(r.fails, exemptFailures(ctx, e, tabs)...)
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
	return fmt.Sprintf("tenant %d (partitions %d), behaviour %d, denied %d, gaps %d, deferred %d, exempt %d, failures %d",
		r.tenant, r.partitions, r.behaviour, r.denied, r.gaps, r.deferredN, r.exempted, len(r.fails))
}

// Table is the honest coverage report. Every number is something that ran; "gaps" are tables where a later row shape was refused by a
// constraint and so was not seeded, and a default-denied partition is counted again below by what was tried on it.
func (r report) Table() string {
	rows := [][2]any{
		{"relations discovered", r.relations}, {"exempt (reviewed, pinned columns)", r.exempted}, {"deferred", r.deferredN},
		{"tenant tables and partitions", r.tenant}, {"  of which partitions", r.partitions},
		{"fully behaviour-tested (every row shape seeded for both tenants)", r.behaviour},
		{"behaviour-tested with skipped row shapes (gaps)", r.gaps},
		{"default-denied partitions (direct seed refused, ops denied)", r.denied},
		{"partitions given rows of both tenants routed through the parent", r.routed},
		{"policy-less partitions checked directly after routing", r.direct}, {"  of which without SELECT (placement not provable by the app)", r.noSelect},
		{"row seeds tried / succeeded for both tenants", fmt.Sprintf("%d / %d", r.tried, r.seeded)},
		{"tables where read / update / delete / insert / truncate ran", fmt.Sprintf("%d / %d / %d / %d / %d",
			r.ops["read"], r.ops["update"], r.ops["delete"], r.ops["insert"], r.ops["truncate"])},
		{"failures", len(r.fails)},
	}
	var b strings.Builder
	for _, x := range rows {
		fmt.Fprintf(&b, "\n  %-70s %v", x[0], x[1])
	}
	return b.String()
}

func TestIsolationSuiteOnMigratedSchema(t *testing.T) {
	d, e := newEnv(t, testkit.Options{})
	_ = d
	r := runSuite(context.Background(), e)
	t.Logf("coverage:%s", r.Table())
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
