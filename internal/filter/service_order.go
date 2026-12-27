package filter

import (
	"fmt"
	"strings"
)

// Direction selects whether a keyset advances in the displayed order or walks it backwards.
type Direction string

const (
	Forward  Direction = "forward"
	Backward Direction = "backward"
)

// Ordering names an allow-listed ordering and its optional overall direction.
type Ordering struct {
	ID   string
	Desc bool
}

// OrderColumn is one static SQL expression in an order tuple. Expr is never caller supplied.
type OrderColumn struct {
	Expr      string
	Desc      bool
	NullsLast bool
}

// OrderSQL is the SQL order tuple and the columns used to continue a keyset walk.
type OrderSQL struct {
	ID   string
	Cols []OrderColumn
}

// SQL returns the static ORDER BY list. Backward reverses every column for before/last queries.
func (o OrderSQL) SQL(dir Direction) (string, error) {
	if dir != Forward && dir != Backward {
		return "", fmt.Errorf("filter: invalid order direction %q", dir)
	}
	parts := make([]string, 0, len(o.Cols))
	for _, col := range o.Cols {
		desc := col.Desc
		if dir == Backward {
			desc = !desc
		}
		way := "ASC"
		if desc {
			way = "DESC"
		}
		nulls := ""
		if col.NullsLast {
			nulls = " NULLS LAST"
			if dir == Backward {
				nulls = " NULLS FIRST"
			}
		}
		parts = append(parts, col.Expr+" "+way+nulls)
	}
	return strings.Join(parts, ", "), nil
}

// CompileOrder returns an order whose identifiers come exclusively from this registry.
func CompileOrder(e Entity, in Ordering) (OrderSQL, error) {
	id := in.ID
	if id == "" {
		id = "priority"
	}
	cols, ok := orderRegistry[e][id]
	if !ok {
		return OrderSQL{}, fmt.Errorf("filter: unknown ordering %q for %s", id, e)
	}
	out := append([]OrderColumn(nil), cols...)
	if in.Desc {
		for i := range out {
			out[i].Desc = !out[i].Desc
		}
	}
	return OrderSQL{ID: id, Cols: out}, nil
}

var orderRegistry = map[Entity]map[string][]OrderColumn{
	EntityIssue: {
		"manual":       {{"i.sort_key COLLATE \"C\"", false, false}, {"i.id", false, false}},
		"priority":     {{"i.priority_sort", false, false}, {"i.updated_at", true, false}, {"i.id", true, false}},
		"updated_at":   {{"i.updated_at", true, false}, {"i.id", true, false}},
		"created_at":   {{"i.created_at", true, false}, {"i.id", true, false}},
		"due_date":     {{"i.due_date", false, true}, {"i.id", false, false}},
		"start_date":   {{"i.start_date", false, true}, {"i.id", false, false}},
		"completed_at": {{"i.completed_at", true, true}, {"i.id", true, false}},
		"estimate":     {{"i.estimate_points", true, true}, {"i.id", true, false}},
		"demand":       {{"i.demand_customer_count", true, false}, {"i.id", true, false}},
		"triage":       {{"i.triage_entered_at", false, false}, {"i.id", false, false}},
	},
	EntityProject: {
		"name":        {{"lower(p.name) COLLATE \"C\"", false, false}, {"p.id", false, false}},
		"target_date": {{"p.target_date", false, true}, {"p.id", false, false}},
		"updated_at":  {{"p.updated_at", true, false}, {"p.id", true, false}},
		"priority":    {{"p.priority_sort", false, false}, {"p.id", false, false}},
		"health":      {{"p.health", false, true}, {"p.id", false, false}},
	},
	EntityCustomer: {
		"name":             {{"lower(c.name) COLLATE \"C\"", false, false}, {"c.id", false, false}},
		"health_score":     {{"c.health_score", true, true}, {"c.id", true, false}},
		"open_issue_count": {{"c.open_issue_count", true, false}, {"c.id", true, false}},
		"updated_at":       {{"c.updated_at", true, false}, {"c.id", true, false}},
	},
}
