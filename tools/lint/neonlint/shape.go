package main

import "strings"

var knownHeads = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`select insert update delete with values create alter drop grant revoke comment truncate copy explain begin start
		commit end rollback abort savepoint release lock analyze vacuum refresh do call set reset show listen unlisten notify load discard
		prepare deallocate execute declare fetch move close cluster reindex table merge import security checkpoint`) {
		knownHeads[w] = true
	}
}

var danglingEnd = map[string]bool{}
var badNext = map[string]map[string]bool{}

func init() {
	for _, w := range strings.Fields(`where from and or not by on join into as set values having group order limit offset union in is between like
		ilike using inner left right full cross outer natural distinct case when then else`) {
		danglingEnd[w] = true
	}
	clauses := map[string]bool{}
	for _, w := range strings.Fields("where group order having limit union from") {
		clauses[w] = true
	}
	for _, k := range strings.Fields("from where having") {
		badNext[k] = clauses
	}
}

// shape is a conservative well-formedness gate, not a SQL parser: a statement whose head is not a known command, whose parentheses
// do not balance, that ends on a dangling keyword, or that has two clause keywords in a row (FROM WHERE) cannot be classified, so
// it is a finding. Run only on top-level SQL (request path sinks, sqlc files, migrations), not on PL/pgSQL bodies.
func shape(ts []token) []issue {
	bad := func(msg string) []issue {
		return []issue{{ts[0].line, "SQL cannot be classified (" + msg + "); refusing to pass", true}}
	}
	if ts[0].kind == tWord && !knownHeads[ts[0].text] {
		return bad("unknown statement head " + ts[0].text)
	}
	depth := 0
	for i, t := range ts {
		if t.kind == tOther && t.text == "(" {
			depth++
		}
		if t.kind == tOther && t.text == ")" {
			depth--
		}
		if depth < 0 {
			return bad("unbalanced parenthesis")
		}
		if t.kind == tWord && i+1 < len(ts) && ts[i+1].kind == tWord && badNext[t.text][ts[i+1].text] {
			return bad("clause keyword " + ts[i+1].text + " directly after " + t.text)
		}
	}
	if depth != 0 {
		return bad("unbalanced parenthesis")
	}
	if last := ts[len(ts)-1]; last.kind == tWord && danglingEnd[last.text] {
		return bad("statement ends on " + last.text)
	}
	return nil
}
