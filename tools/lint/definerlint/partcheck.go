package main

import "sort"

// checkParts asserts the partition contract of data-model/01 4.5: every partition has ENABLE and FORCE ROW LEVEL SECURITY, no policy of its
// own (a child reaches no row on its own) and exactly the grants of its parent, judged on the final state of the tree.
func checkParts(s *tblState) []finding {
	var names []string
	for n := range s.parts {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []finding
	for _, n := range names {
		p := s.parts[n]
		add := func(rule, msg string) { out = append(out, finding{p.file, p.line, rule, short(n) + ": " + msg}) }
		if !s.enabled[n] || !s.forced[n] {
			add("partition-rls", "partition of "+short(p.parent)+" lacks ENABLE and FORCE ROW LEVEL SECURITY (a table owner would bypass the parent's policy)")
		}
		if len(s.policies[n]) > 0 {
			add("partition-policy", "partition has a policy of its own; rows are reached only through "+short(p.parent))
		}
		missing, extra := diff(s.grants[p.parent], s.grants[n]), diff(s.grants[n], s.grants[p.parent])
		if len(missing)+len(extra) > 0 {
			add("partition-grants", "grants differ from parent "+short(p.parent)+"; missing "+list(missing)+", extra "+list(extra))
		}
	}
	return out
}

func list(s []string) string {
	if len(s) == 0 {
		return "none"
	}
	if len(s) > 3 {
		return join(s[:3]) + " and " + itoa(len(s)-3) + " more"
	}
	return join(s)
}
