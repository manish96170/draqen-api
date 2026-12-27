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
	Codec     CursorCodec
}

// Fingerprint is the complete effective order specification used to bind a cursor.
func (o OrderSQL) Fingerprint() string {
	if !o.trusted() {
		return ""
	}
	return o.fingerprint()
}

func (o OrderSQL) fingerprint() string {
	parts := []string{o.ID}
	for _, c := range o.Cols {
		parts = append(parts, fmt.Sprintf("%s:%t:%t:%s", c.Expr, c.Desc, c.NullsLast, c.Codec))
	}
	return strings.Join(parts, "|")
}

// OrderSQL is the SQL order tuple and the columns used to continue a keyset walk.
type OrderSQL struct {
	ID     string
	Cols   []OrderColumn
	entity Entity
	spec   string
}

func (o OrderSQL) trusted() bool { return o.spec != "" && o.spec == o.fingerprint() }

// SQL returns the static ORDER BY list. Backward reverses every column for before/last queries.
func (o OrderSQL) SQL(dir Direction) (string, error) {
	if !o.trusted() || dir != Forward && dir != Backward {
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
	o := OrderSQL{ID: id, Cols: out, entity: e}
	o.spec = o.fingerprint()
	return o, nil
}

var orderRegistry = map[Entity]map[string][]OrderColumn{
	EntityIssue: {
		"manual":       {{"i.sort_key COLLATE \"C\"", false, false, CodecText}, {"i.id", false, false, CodecUUID}},
		"priority":     {{"i.priority_sort", false, false, CodecInt8}, {"i.updated_at", true, false, CodecTime}, {"i.id", true, false, CodecUUID}},
		"updated_at":   {{"i.updated_at", true, false, CodecTime}, {"i.id", true, false, CodecUUID}},
		"created_at":   {{"i.created_at", true, false, CodecTime}, {"i.id", true, false, CodecUUID}},
		"due_date":     {{"i.due_date", false, true, CodecDate}, {"i.id", false, false, CodecUUID}},
		"start_date":   {{"i.start_date", false, true, CodecDate}, {"i.id", false, false, CodecUUID}},
		"completed_at": {{"i.completed_at", true, true, CodecTime}, {"i.id", true, false, CodecUUID}},
		"estimate":     {{"i.estimate_points", true, true, CodecNumeric}, {"i.id", true, false, CodecUUID}},
		"demand":       {{"COALESCE((SELECT s.demand_customer_count FROM issue_support s WHERE s.workspace_id = i.workspace_id AND s.issue_id = i.id), 0)", true, false, CodecInt8}, {"i.id", true, false, CodecUUID}},
		"triage":       {{"i.triage_entered_at", false, false, CodecTime}, {"i.id", false, false, CodecUUID}},
	},
	EntityProject: {
		"name":        {{"lower(p.name) COLLATE \"C\"", false, false, CodecText}, {"p.id", false, false, CodecUUID}},
		"target_date": {{"p.target_date", false, true, CodecDate}, {"p.id", false, false, CodecUUID}},
		"updated_at":  {{"p.updated_at", true, false, CodecTime}, {"p.id", true, false, CodecUUID}},
		"priority":    {{"p.priority_sort", false, false, CodecInt8}, {"p.id", false, false, CodecUUID}},
		"health":      {{"p.health", false, true, CodecText}, {"p.id", false, false, CodecUUID}},
	},
	EntityCustomer: {
		"name":             {{"lower(c.name) COLLATE \"C\"", false, false, CodecText}, {"c.id", false, false, CodecUUID}},
		"health_score":     {{"c.health_score", true, true, CodecInt8}, {"c.id", true, false, CodecUUID}},
		"open_issue_count": {{"c.open_issue_count", true, false, CodecInt8}, {"c.id", true, false, CodecUUID}},
		"updated_at":       {{"c.updated_at", true, false, CodecTime}, {"c.id", true, false, CodecUUID}},
	},
}
