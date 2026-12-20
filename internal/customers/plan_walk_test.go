package customers

import "encoding/json"

// feedRows walks an EXPLAIN (ANALYZE, FORMAT JSON) plan and returns the largest number of rows actually fed into any Sort, Incremental Sort, Gather Merge or
// Merge Append node (the sum of its children's Actual Rows x Actual Loops), and whether a Seq Scan over `table` occurs. A plan with no such node gives 0.
func feedRows(plan map[string]any, table string) (rows int, seq bool) {
	typ, _ := plan["Node Type"].(string)
	kids, _ := plan["Plans"].([]any)
	sum := 0
	for _, k := range kids {
		c, _ := k.(map[string]any)
		r, s := feedRows(c, table)
		rows, seq = max(rows, r), seq || s
		sum += int(num(c["Actual Rows"]) * loops(c))
	}
	switch typ {
	case "Sort", "Incremental Sort", "Gather Merge", "Merge Append":
		rows = max(rows, sum)
	case "Seq Scan":
		if rel, _ := plan["Relation Name"].(string); rel == table {
			seq = true
		}
	}
	return rows, seq
}

func num(v any) float64 { f, _ := v.(float64); return f }

func loops(n map[string]any) float64 {
	if l := num(n["Actual Loops"]); l > 0 {
		return l
	}
	return 1
}

func parsePlan(raw []byte) (map[string]any, error) {
	var doc []struct{ Plan map[string]any }
	if err := json.Unmarshal(raw, &doc); err != nil || len(doc) != 1 {
		return nil, err
	}
	return doc[0].Plan, nil
}
