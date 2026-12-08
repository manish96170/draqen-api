package glossary

import "sort"

type cand struct {
	rs, re int // rune range in the original text
	bs, be int // byte range
	e      *Entry
}

// Match returns the accepted matches of text in text order (RULE-9): the
// candidates of all entries are taken greedily by length desc, scope rank,
// mode rank, priority, start, then entry ID, and a candidate is dropped when
// it overlaps one already taken. Matches never overlap and the result does not
// depend on map or goroutine order.
func (a *Automaton) Match(text string, opt Options) []Match {
	if text == "" {
		return nil
	}
	rs := []rune(text)
	bytePos := make([]int, 0, len(rs)+1)
	for i := range text {
		bytePos = append(bytePos, i)
	}
	bytePos = append(bytePos, len(text))
	cs := a.literalCands(rs, bytePos, opt)
	cs = append(cs, a.regexCands(text, rs, bytePos, opt)...)
	return choose(cs, len(text), opt.Blocked)
}

func choose(cs []cand, n int, blocked []Span) []Match {
	sort.SliceStable(cs, func(i, j int) bool { return less(cs[i], cs[j]) })
	taken := make([]bool, n)
	var out []Match
	for _, c := range cs {
		if c.bs >= c.be || touches(blocked, c.bs, c.be) || anyTaken(taken, c.bs, c.be) {
			continue
		}
		for k := c.bs; k < c.be; k++ {
			taken[k] = true
		}
		out = append(out, Match{Start: c.bs, End: c.be, Entry: c.e})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

func less(x, y cand) bool {
	if lx, ly := x.re-x.rs, y.re-y.rs; lx != ly {
		return lx > ly
	}
	if x.e.Scope != y.e.Scope {
		return x.e.Scope < y.e.Scope
	}
	if x.e.Mode != y.e.Mode {
		return x.e.Mode < y.e.Mode
	}
	if x.e.Priority != y.e.Priority {
		return x.e.Priority < y.e.Priority
	}
	if x.rs != y.rs {
		return x.rs < y.rs
	}
	return string(x.e.ID[:]) < string(y.e.ID[:])
}

func touches(blocked []Span, s, e int) bool {
	for _, b := range blocked {
		if s < b.End && b.Start < e {
			return true
		}
	}
	return false
}

func anyTaken(taken []bool, s, e int) bool {
	for k := s; k < e; k++ {
		if taken[k] {
			return true
		}
	}
	return false
}
