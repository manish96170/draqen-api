package filter

import (
	"sort"
	"strings"
)

// editDistance is the optimal string alignment (restricted Damerau-Levenshtein) distance of a and b.
func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	d := make([][]int, len(ra)+1)
	for i := range d {
		d[i] = make([]int, len(rb)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(ra); i++ {
		for j := 1; j <= len(rb); j++ {
			c := 1
			if ra[i-1] == rb[j-1] {
				c = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+c)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(ra)][len(rb)]
}

// nearest returns up to limit candidates within distance 2 of word (F07 8.4.3), nearest first, then alphabetical.
func nearest(word string, cands []string, limit int) []string {
	w := strings.ToLower(word)
	type hit struct {
		s string
		d int
	}
	const maxD = 2
	var hits []hit
	seen := map[string]bool{}
	for _, c := range cands {
		if d := editDistance(w, strings.ToLower(c)); d <= maxD && d < len([]rune(w)) && !seen[c] {
			seen[c] = true
			hits = append(hits, hit{c, d})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].d < hits[j].d || hits[i].d == hits[j].d && hits[i].s < hits[j].s })
	var out []string
	for i := 0; i < len(hits) && i < limit; i++ {
		out = append(out, hits[i].s)
	}
	return out
}

// otherEntity names an entity whose registry has a field called name, for the hint of an unknown field.
func otherEntity(name string) string {
	l := strings.ToLower(name)
	for _, e := range []Entity{EntityIssue, EntityProject, EntityCustomer} {
		for _, f := range Registry(e) {
			if f.Key == l || has(f.Aliases, l) {
				return string(e)
			}
		}
	}
	return ""
}

// opsHint lists the query operators a field accepts, derived from its registry operators.
func opsHint(fd Field) string {
	ops := []string{":", "=", "!=", "!:"}
	if has(fd.Ops, "lt") {
		ops = append(ops, "<", "<=", ">", ">=")
	}
	if fd.Type == TString {
		ops = append(ops, ".contains", ".icontains", ".starts", ".ends", ".eqi")
	}
	if has(fd.Ops, "some") {
		ops = append(ops, ".some:(", ".every:(", ".none:(")
	}
	return "valid operators for " + fd.Key + ": " + strings.Join(ops, " ")
}
