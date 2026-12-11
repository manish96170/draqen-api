package partitions

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// A table that has only its DEFAULT partition in partition_registry (rule H of the base migrations note: the owning module registers the table, no month is
// written into a base file) is bootstrapped by the creator: its period cannot be read from a bounded partition, so it comes from partition_registry.period
// (day or month); a registration without it means monthly. A table with any bounded registry row, in any state, is never read here.
const defaultOnlySQL = `SELECT parent_table, array_agg(DISTINCT class ORDER BY class), coalesce(array_agg(DISTINCT period ORDER BY period) FILTER (WHERE period IS NOT NULL), '{}')
  FROM partition_registry GROUP BY parent_table
  HAVING bool_and(range_from = '-infinity' AND range_to = 'infinity' AND state = 'attached') ORDER BY parent_table`

func loadDefaultOnly(ctx context.Context, q sender) ([]Table, error) {
	var out []Table
	err := eachRow(ctx, q, defaultOnlySQL, nil, func(rows pgx.Rows) error {
		var parent string
		var classes, periods []string
		if err := rows.Scan(&parent, &classes, &periods); err != nil {
			return err
		}
		t, err := buildDefaultOnly(parent, classes, periods)
		out = append(out, t)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("partitions: read the registry: %w", err)
	}
	return out, nil
}

func buildDefaultOnly(parent string, classes, periods []string) (Table, error) {
	if !identRe.MatchString(parent) {
		return Table{}, fmt.Errorf("partitions: unsafe table name %q in the registry", parent)
	}
	if len(classes) != 1 || !Class(classes[0]).Valid() {
		return Table{}, fmt.Errorf("partitions: %s must have exactly one class of S, M, L in the registry, has %v", parent, classes)
	}
	t := Table{Parent: parent, Class: Class(classes[0]), Period: Monthly}
	switch {
	case len(periods) > 1:
		return Table{}, fmt.Errorf("partitions: %s has more than one period in the registry: %v", parent, periods)
	case len(periods) == 1 && (Period(periods[0]) == Daily || Period(periods[0]) == Monthly):
		t.Period = Period(periods[0])
	case len(periods) == 1:
		return Table{}, fmt.Errorf("partitions: %s has the unknown period %q in the registry", parent, periods[0])
	}
	return t, nil
}
