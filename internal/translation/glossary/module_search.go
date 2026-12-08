package glossary

import "sort"

// literalCands runs the automaton over the normalised text and maps every hit
// back to the original rune range (F24 8.4).
func (a *Automaton) literalCands(rs []rune, bytePos []int, opt Options) []cand {
	norm, toOrig := normalizeWithMap(string(rs))
	var out []cand
	node := int(0)
	for i, r := range norm {
		node = a.step(node, r)
		for n := a.outNode(node); n >= 0; n = a.dict[n] {
			for ei := a.head[n]; ei >= 0; ei = a.next[ei] {
				e := &a.entries[ei]
				if _, skip := opt.Excluded[e.ID]; skip {
					continue
				}
				s, end := toOrig[i+1-int(a.nlen[ei])], toOrig[i]+1
				if !boundaryOK(e.Mode, rs, s, end) || e.Mode == ModeExact && !equalsExact(rs[s:end], e.Term) {
					continue
				}
				out = append(out, cand{rs: s, re: end, bs: bytePos[s], be: bytePos[end], e: e})
			}
		}
	}
	return out
}

func (a *Automaton) step(node int, r rune) int {
	for {
		if t, ok := a.edges[edgeKey(node, r)]; ok {
			return t
		}
		if node == 0 {
			return 0
		}
		node = a.fail[node]
	}
}

// outNode is the node itself when it ends an entry, else its dictionary link.
func (a *Automaton) outNode(n int) int {
	if a.head[n] >= 0 {
		return n
	}
	return a.dict[n]
}

func (a *Automaton) regexCands(text string, rs []rune, bytePos []int, opt Options) []cand {
	var out []cand
	for i := range a.regexes {
		r := &a.regexes[i]
		if _, skip := opt.Excluded[r.entry.ID]; skip {
			continue
		}
		for _, sp := range r.re.FindAllStringIndex(text, -1) {
			if sp[0] == sp[1] {
				continue
			}
			s, e := sort.SearchInts(bytePos, sp[0]), sort.SearchInts(bytePos, sp[1])
			out = append(out, cand{rs: s, re: e, bs: sp[0], be: sp[1], e: &r.entry})
		}
	}
	return out
}
