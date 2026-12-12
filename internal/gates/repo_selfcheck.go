package gates

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// sqlGateTypes reads the instance registry (no workspace column, no RLS: F00-U108).
const sqlGateTypes = `-- name: GateTypesAll :many
SELECT key, schema_version, requires_entitlement, applicable_on FROM gate_types ORDER BY key`

// SelfCheckReport lists what differs. Orphans are table keys with no registered type: they fail closed at runtime (RULE-22), so they are not
// a boot error (the table still seeds required_fields and role_in, which the trim of round 3 removed from the launch types).
type SelfCheckReport struct{ Orphans []string }

// SelfCheck is the boot check of F06 8.3: every registered type exists in gate_types with the same schema version, entitlement and
// applicable_on, else ErrRegistryDrift (the process must refuse to start). The boot path calls it with the instance pool or any querier.
func SelfCheck(ctx context.Context, q db.Querier, reg *Registry) (*SelfCheckReport, error) {
	rows, err := q.Query(ctx, sqlGateTypes)
	if err != nil {
		return nil, fmt.Errorf("gates: read gate_types: %w", err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	var problems []string
	rep := &SelfCheckReport{}
	for rows.Next() {
		var (
			key, ent string
			entp     *string
			ver      int
			on       []string
		)
		if err = rows.Scan(&key, &ver, &entp, &on); err != nil {
			return nil, fmt.Errorf("gates: scan gate_types: %w", err)
		}
		if entp != nil {
			ent = *entp
		}
		seen[key] = true
		t, ok := reg.Get(key)
		if !ok {
			rep.Orphans = append(rep.Orphans, key)
			continue
		}
		problems = append(problems, diff(t, ver, ent, on)...)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("gates: read gate_types: %w", err)
	}
	for _, k := range reg.Keys() {
		if !seen[k] {
			problems = append(problems, k+": missing from gate_types")
		}
	}
	if len(problems) > 0 {
		return rep, fmt.Errorf("%w: %s", ErrRegistryDrift, strings.Join(problems, "; "))
	}
	return rep, nil
}

func diff(t Type, ver int, ent string, on []string) []string {
	var p []string
	if t.SchemaVersion() != ver {
		p = append(p, fmt.Sprintf("%s: schema_version %d != %d", t.Key(), t.SchemaVersion(), ver))
	}
	if t.RequiresEntitlement() != ent {
		p = append(p, t.Key()+": requires_entitlement differs")
	}
	want := slices.Clone(t.ApplicableOn())
	slices.Sort(want)
	slices.Sort(on)
	if !slices.Equal(want, on) {
		p = append(p, t.Key()+": applicable_on differs")
	}
	return p
}
