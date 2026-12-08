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
//
// Candidates with an identical span are reduced to the best one as they are
// found. When the distinct candidates of one call exceed min(MaxCandidates,
// 8*runes+64), Match fails with ErrTooManyCandidates and returns no matches:
// callers must treat it as a failed segment, never as "no terms".
func (a *Automaton) Match(text string, opt Options) ([]Match, error) {
	if text == "" {
		return nil, nil
	}
	rs := []rune(text)
	bytePos := make([]int, 0, len(rs)+1)
	for i := range text {
		bytePos = append(bytePos, i)
	}
	bytePos = append(bytePos, len(text))
	col := newCollector(len(rs))
	if err := a.literalCands(rs, bytePos, opt, col); err != nil {
		return nil, err
	}
	if err := a.regexCands(text, bytePos, opt, col); err != nil {
		return nil, err
	}
	return choose(col.cs, len(text), opt.Blocked), nil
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
