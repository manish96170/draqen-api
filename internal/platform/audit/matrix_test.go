package audit_test

import (
	"fmt"
	"sort"
	"testing"
)

// seed is one row of retention_targets as the database holds it.
type seed struct {
	key          string
	days         *int
	min, max     int
	configurable bool
	mechanism    string
	class        *string
	planKey      *string
	importance   bool
}

func eq[T comparable](a, b *T) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func show[T any](p *T) string {
	if p == nil {
		return "NULL"
	}
	return fmt.Sprint(*p)
}

// matrixDiff compares the seeded registry with the typed matrix both ways and returns one line per difference; empty means equal. It fails on a key in the
// seed that no entry decides (a class added without a decision), on a typed key the seed lacks, on any differing value, and when the configurable set is
// not exactly the seven keys of B55-5.
func matrixDiff(got []seed) []string {
	var out []string
	typed := map[string]want{}
	for _, w := range classes {
		typed[w.key] = w
	}
	for _, k := range fixedOthers {
		if _, dup := typed[k]; dup {
			out = append(out, "matrix lists "+k+" twice")
		}
		typed[k] = want{key: k, configurable: false}
	}
	seen := map[string]bool{}
	var cfg []string
	for _, g := range got {
		seen[g.key] = true
		w, ok := typed[g.key]
		switch {
		case !ok:
			out = append(out, "seeded class without a matrix entry: "+g.key)
			continue
		case g.configurable != w.configurable:
			out = append(out, fmt.Sprintf("%s: configurable %v, matrix %v", g.key, g.configurable, w.configurable))
		case g.importance != w.importance:
			out = append(out, fmt.Sprintf("%s: supports_importance %v, matrix %v", g.key, g.importance, w.importance))
		}
		if g.configurable {
			cfg = append(cfg, g.key)
		}
		if w.mechanism == "" {
			if g.class != nil && *g.class == "M" {
				out = append(out, g.key+": a fixed key outside 14.1 is not tier M")
			}
			continue
		}
		if !eq(g.days, w.days) || g.min != w.min || g.max != w.max || g.mechanism != w.mechanism || !eq(g.class, w.class) || !eq(g.planKey, w.planKey) {
			out = append(out, fmt.Sprintf("%s: seed days=%s min=%d max=%d %s tier=%s plan=%s; matrix days=%s min=%d max=%d %s tier=%s plan=%s", g.key,
				show(g.days), g.min, g.max, g.mechanism, show(g.class), show(g.planKey), show(w.days), w.min, w.max, w.mechanism, show(w.class), show(w.planKey)))
		}
	}
	for k := range typed {
		if !seen[k] {
			out = append(out, "matrix entry without a seeded class: "+k)
		}
	}
	for _, a := range absent {
		if seen[a] {
			out = append(out, "removed key is seeded: "+a)
		}
	}
	sort.Strings(cfg)
	if fmt.Sprint(cfg) != fmt.Sprint(configurable) {
		out = append(out, fmt.Sprintf("configurable set is %v, want %v", cfg, configurable))
	}
	sort.Strings(out)
	return out
}

func fromMatrix() (rows []seed) {
	for _, w := range classes {
		rows = append(rows, seed(w))
	}
	for _, k := range fixedOthers {
		rows = append(rows, seed{key: k, mechanism: "batch_delete"})
	}
	return rows
}

// The comparator is the test: each mutation of an equal registry must be reported, otherwise a changed seed could pass.
func TestMatrixDiffReportsEveryMutation(t *testing.T) {
	if d := matrixDiff(fromMatrix()); len(d) != 0 {
		t.Fatalf("the matrix differs from itself: %v", d)
	}
	for name, mut := range map[string]func(r []seed) []seed{
		"class added without an entry": func(r []seed) []seed { return append(r, seed{key: "new.class", mechanism: "batch_delete"}) },
		"entry missing from the seed":  func(r []seed) []seed { return r[1:] },
		"audit_payloads configurable":  func(r []seed) []seed { r[1].configurable = true; return r },
		"audit_log fixed":              func(r []seed) []seed { r[0].configurable = false; return r },
		"extra configurable key":       func(r []seed) []seed { r[2].configurable = true; return r },
		"days changed":                 func(r []seed) []seed { r[4].days = ptr(31); return r },
		"tier changed":                 func(r []seed) []seed { r[0].class = ptr("M"); return r },
		"mechanism changed":            func(r []seed) []seed { r[6].mechanism = bd; return r },
		"plan key dropped":             func(r []seed) []seed { r[1].planKey = nil; return r },
		"importance flag":              func(r []seed) []seed { r[len(classes)+1].importance = true; return r },
		"removed key back":             func(r []seed) []seed { return append(r, seed{key: "webhook_payload_days", mechanism: bd}) },
	} {
		if len(matrixDiff(mut(fromMatrix()))) == 0 {
			t.Errorf("%s: not reported", name)
		}
	}
}

func TestMatrixTypedIsConsistent(t *testing.T) {
	if len(configurable) != 7 {
		t.Fatalf("%d configurable keys", len(configurable))
	}
	n := 0
	for _, w := range classes {
		if w.configurable {
			n++
		}
		if w.class != nil && *w.class == "M" && (w.days == nil || *w.days != 90) {
			t.Errorf("%s: tier M is 90 days fixed", w.key)
		}
		if w.mechanism == pd && w.class == nil {
			t.Errorf("%s: a partition drop needs a tier", w.key)
		}
		if !w.configurable && w.days != nil && (w.min != *w.days || w.max != *w.days) {
			t.Errorf("%s: a fixed key with an age has min = max = days", w.key)
		}
	}
	if n != len(configurable) {
		t.Errorf("%d typed configurable keys, want %d", n, len(configurable))
	}
}
