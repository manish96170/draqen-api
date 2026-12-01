//go:build dbtest

package security

import (
	"fmt"
	"strings"
)

// report is the result of one suite run: the failures and what was covered, by kind. The counts are what ran, not what was attempted.
type report struct {
	fails                                         []string
	tenant, partitions, behaviour, denied         int
	gaps, routed, direct, noSelect                int
	exempted, deferredN, relations, tried, seeded int
	byApp, byDefiner, byOwner, placed             int
	privOnly, privRows, attackedRows              int
	skips                                         []string
	ops                                           map[string]int
}

func (r *report) add(res probeResult) {
	r.fails = append(r.fails, res.fails...)
	r.tried, r.seeded = r.tried+res.tried, r.seeded+res.ok
	r.placed += res.placed
	r.skips = append(r.skips, res.skips...)
	r.byApp, r.byDefiner, r.byOwner = r.byApp+res.byApp, r.byDefiner+res.byDefiner, r.byOwner+res.byOwner
	r.routed, r.direct, r.noSelect = r.routed+res.routed, r.direct+res.kidsDirect, r.noSelect+res.kidsNoSelect
	for op := range res.ops {
		r.ops[op]++
	}
	attacked := false
	for _, op := range []string{"read", "update", "delete", "insert"} {
		attacked = attacked || res.ops[op]
	}
	switch {
	case len(res.fails) > 0:
	case res.denied:
		r.denied++
	case !attacked:
		r.privOnly, r.privRows = r.privOnly+1, r.privRows+res.ok
	case res.tried != res.ok:
		r.attackedRows += res.ok
		r.gaps++
	default:
		r.attackedRows += res.ok
		r.behaviour++
	}
}

func (r report) String() string {
	return fmt.Sprintf("tenant %d (partitions %d), attacked %d, privilege-only %d, denied %d, gaps %d, deferred %d, exempt %d, failures %d",
		r.tenant, r.partitions, r.behaviour, r.privOnly, r.denied, r.gaps, r.deferredN, r.exempted, len(r.fails))
}

// Table is the honest coverage report. Every number is something that ran; "gaps" are tables where a later row shape was refused by a
// constraint and so was not seeded, and a default-denied partition is counted again below by what was tried on it.
func (r report) Table() string {
	rows := [][2]any{
		{"relations discovered", r.relations}, {"exempt (reviewed, pinned columns)", r.exempted}, {"deferred", r.deferredN},
		{"tenant tables and partitions", r.tenant}, {"  of which partitions", r.partitions},
		{"ATTACKED with confirmed rows, every row shape seeded (read/update/delete/insert exercised)", r.behaviour},
		{"ATTACKED with confirmed rows, some row shapes skipped (gaps)", r.gaps},
		{"privilege-denial only (rows confirmed, app holds no read/update/delete/insert privilege)", r.privOnly},
		{"default-denied partitions (direct seed refused, ops denied)", r.denied},
		{"partitions given rows of both tenants routed through the parent", r.routed},
		{"partition placements proved as the owner (row seen in the child through the parent)", r.placed},
		{"policy-less partitions checked directly after routing", r.direct}, {"  of which without SELECT for the app role", r.noSelect},
		{"seeds tried / succeeded and confirmed as the owner for both tenants", fmt.Sprintf("%d / %d", r.tried, r.seeded)},
		{"  of which rows of attacked tables / of privilege-denial-only tables", fmt.Sprintf("%d / %d", r.attackedRows, r.privRows)},
		{"  of which through the app role / a definer call / the owner step", fmt.Sprintf("%d / %d / %d", r.byApp, r.byDefiner, r.byOwner)},
		{"tables where read / update / delete / insert / truncate ran", fmt.Sprintf("%d / %d / %d / %d / %d",
			r.ops["read"], r.ops["update"], r.ops["delete"], r.ops["insert"], r.ops["truncate"])},
		{"tables with update privilege-denied (not attacked) / row-move probe ran", fmt.Sprintf("%d / %d", r.ops["update-denied"], r.ops["update-move"])},
		{"failures", len(r.fails)},
	}
	rows = append(rows[:len(rows)-1], [2]any{"seed shapes refused by a constraint (listed in skipAllow)", len(r.skips)}, rows[len(rows)-1])
	var b strings.Builder
	for _, x := range rows {
		fmt.Fprintf(&b, "\n  %-70s %v", x[0], x[1])
	}
	for _, k := range sortedSkips(r.skips) {
		fmt.Fprintf(&b, "\n    skip: %s", k)
	}
	return b.String()
}
