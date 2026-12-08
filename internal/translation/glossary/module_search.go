package glossary

import (
	"sort"

	"github.com/google/uuid"
)

// literalCands runs the automaton over the normalised text and maps every hit
// back to the original rune range (F24 8.4).
func (a *Automaton) literalCands(rs []rune, bytePos []int, opt Options, col *collector) error {
	norm, toOrig := normalizeWithMap(string(rs))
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
				if err := col.add(cand{rs: s, re: end, bs: bytePos[s], be: bytePos[end], e: e}); err != nil {
					return err
				}
			}
		}
	}
	return nil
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

func (a *Automaton) regexCands(text string, bytePos []int, opt Options, col *collector) error {
	for i := range a.regexes {
		best := bestEntry(a.regexes[i].entries, opt.Excluded)
		if best == nil {
			continue
		}
		for _, sp := range a.regexes[i].re.FindAllStringIndex(text, col.limit+1) {
			if sp[0] == sp[1] {
				continue
			}
			s, e := sort.SearchInts(bytePos, sp[0]), sort.SearchInts(bytePos, sp[1])
			if err := col.add(cand{rs: s, re: e, bs: sp[0], be: sp[1], e: best}); err != nil {
				return err
			}
		}
	}
	return nil
}

// bestEntry is the entry of a same-pattern group that wins RULE-9 on every
// span (the span, hence the length and start, is common to the group).
func bestEntry(es []*Entry, excluded map[uuid.UUID]struct{}) *Entry {
	var best *Entry
	for _, e := range es {
		if _, skip := excluded[e.ID]; skip {
			continue
		}
		if best == nil || less(cand{e: e}, cand{e: best}) {
			best = e
		}
	}
	return best
}
