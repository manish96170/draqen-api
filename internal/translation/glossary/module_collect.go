package glossary

// collector gathers the candidates of one Match call. Candidates with the
// same byte span collapse to the best one by RULE-9 order as they arrive, and
// the number of distinct candidates is capped, so memory stays bounded however
// many entries match the same text.
type collector struct {
	cs    []cand
	at    map[[2]int]int
	limit int
}

// candidateLimit is the cap for a text of n runes: 8 per rune plus a small
// constant, never more than MaxCandidates.
func candidateLimit(n int) int {
	return min(MaxCandidates, 8*n+64)
}

func newCollector(runes int) *collector {
	return &collector{at: map[[2]int]int{}, limit: candidateLimit(runes)}
}

func (c *collector) add(x cand) error {
	k := [2]int{x.bs, x.be}
	if i, ok := c.at[k]; ok {
		if less(x, c.cs[i]) {
			c.cs[i] = x
		}
		return nil
	}
	if len(c.cs) >= c.limit {
		return ErrTooManyCandidates
	}
	c.at[k] = len(c.cs)
	c.cs = append(c.cs, x)
	return nil
}
