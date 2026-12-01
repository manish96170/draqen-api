//go:build dbtest

package security

import (
	"errors"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// A generated seed shape that a table's own CHECK, FK or unique constraint refuses is a documented gap, never a silent one: the first
// (primary, valid) shape of every table must seed, the other layouts are tried and, where the table's constraints cannot accept that layout,
// refused. Each refusal must be listed here exactly (table|shape|SQLSTATE|constraint) with an owner and a one-line reason. The run fails on a
// refusal that is not listed and on a listed one that no longer happens (stale); the list is printed in the coverage table.
type skipEntry struct{ owner, reason string }

func skipKey(t table, s stmt, err error, suffix string) string {
	var pe *pgconn.PgError
	name := ""
	if errors.As(err, &pe) {
		name = pe.ConstraintName
	}
	return t.full() + "|" + s.shape + "|" + state(err) + "|" + name + suffix
}

// skipAllow: reviewed skips of the migrated schema. workspace_plans has the workspace as its primary key (one row per workspace), so every
// layout after the first collides by design; the table is seeded through the owner step, which does not expose the constraint name (empty).
var skipAllow = map[string]skipEntry{
	"public.workspace_plans|k1:|23505|":             {f00, onePerWorkspace},
	"public.workspace_plans|k2:|23505|":             {f00, onePerWorkspace},
	"public.workspace_plans|k3:seat_weights|23505|": {f00, onePerWorkspace},
	"public.workspace_plans|k4:seat_weights|23505|": {f00, onePerWorkspace},
	"public.workspace_plans|k4:seats|23505|":        {f00, onePerWorkspace},
}

const onePerWorkspace = "primary key is workspace_id: one row per workspace, a second layout of the same workspace is refused by design"

func skipFailures(got []string) []string { return skipFailuresIn(skipAllow, got) }

func skipFailuresIn(allow map[string]skipEntry, got []string) (f []string) {
	seen := map[string]bool{}
	for _, k := range got {
		seen[k] = true
		if e, ok := allow[k]; !ok {
			f = append(f, "seed shape refused by a constraint and not listed in skipAllow: "+k)
		} else if strings.TrimSpace(e.owner) == "" || strings.TrimSpace(e.reason) == "" {
			f = append(f, "skipAllow entry "+k+" needs an owner and a reason")
		}
	}
	for k := range allow {
		if !seen[k] {
			f = append(f, "skipAllow entry "+k+" no longer happens (stale): remove it")
		}
	}
	return f
}

func sortedSkips(got []string) []string {
	out := append([]string(nil), got...)
	sort.Strings(out)
	return out
}
