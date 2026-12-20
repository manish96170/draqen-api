package customers

import "testing"

func TestFeedRowsWalker(t *testing.T) {
	for name, c := range map[string]struct {
		plan string
		rows int
		seq  bool
	}{
		"sort":                    {`[{"Plan":{"Node Type":"Sort","Plans":[{"Node Type":"Bitmap Heap Scan","Actual Rows":900,"Actual Loops":1}]}}]`, 900, false},
		"incremental under limit": {`[{"Plan":{"Node Type":"Limit","Plans":[{"Node Type":"Incremental Sort","Plans":[{"Node Type":"Index Scan","Actual Rows":300,"Actual Loops":4}]}]}}]`, 1200, false},
		"gather merge":            {`[{"Plan":{"Node Type":"Gather Merge","Plans":[{"Node Type":"Sort","Actual Rows":10,"Actual Loops":2,"Plans":[{"Node Type":"Index Scan","Actual Rows":50,"Actual Loops":2}]}]}}]`, 100, false},
		"no sort":                 {`[{"Plan":{"Node Type":"Limit","Plans":[{"Node Type":"Index Scan","Actual Rows":50,"Actual Loops":1}]}}]`, 0, false},
		"seq scan":                {`[{"Plan":{"Node Type":"Limit","Plans":[{"Node Type":"Seq Scan","Relation Name":"customers","Actual Rows":50,"Actual Loops":1}]}}]`, 0, true},
		"other seq":               {`[{"Plan":{"Node Type":"Seq Scan","Relation Name":"x"}}]`, 0, false},
	} {
		p, err := parsePlan([]byte(c.plan))
		if err != nil {
			t.Fatal(err)
		}
		if rows, seq := feedRows(p, "customers"); rows != c.rows || seq != c.seq {
			t.Errorf("%s: rows %d seq %v, want %d %v", name, rows, seq, c.rows, c.seq)
		}
	}
}
