package glossary

import (
	"fmt"
	"regexp"
)

// regexEntry is one compiled pattern with every entry that uses it, so
// identical patterns are scanned once.
type regexEntry struct {
	re      *regexp.Regexp
	entries []*Entry
}

// Automaton is an immutable Aho-Corasick automaton over normalised runes
// (normalizeWithMap) plus the compiled regex entries. It is safe for
// concurrent use after Build.
type Automaton struct {
	edges   map[edge]int // (node, rune) -> child
	fail    []int
	dict    []int // nearest proper suffix node that ends an entry, or -1
	head    []int // first entry ending at the node, or -1
	next    []int // per entry: next entry ending at the same node, or -1
	nlen    []int // per entry: length in normalised runes
	entries []Entry
	regexes []regexEntry
	nodes   int
	work    *int // test seam, nil in production: counts trie steps and failure-link steps of Build
}

type edge struct{ node, r int }

func (a *Automaton) tick() {
	if a.work != nil {
		*a.work++
	}
}

func edgeKey(node int, r rune) edge { return edge{node, int(r)} }

// Build compiles entries. Terms are normalised like term_normalized (leading
// and trailing space dropped); regex entries go through CompileRegex.
func Build(entries []Entry) (*Automaton, error) { return build(entries, nil) }

// build is Build with an optional counter of the work done (trie steps plus failure-link steps).
func build(entries []Entry, work *int) (*Automaton, error) {
	if len(entries) > MaxEntries {
		return nil, fmt.Errorf("%w: %d", ErrTooManyEntry, len(entries))
	}
	runes := 0
	for i := range entries {
		runes += len(entries[i].Term)
	}
	a := &Automaton{edges: make(map[edge]int, runes+1), work: work}
	a.fail, a.dict, a.head = make([]int, 1, runes+1), []int{-1}, []int{-1}
	child, sib, crune := []int{-1}, []int{-1}, []rune{0} // first child, next sibling, edge rune per node (BFS only)
	for i := range entries {
		e := entries[i]
		if err := a.add(e, &child, &sib, &crune); err != nil {
			return nil, fmt.Errorf("entry %s: %w", e.ID, err)
		}
	}
	a.nodes = len(a.fail)
	a.link(child, sib, crune)
	return a, nil
}

func (a *Automaton) add(e Entry, child, sib *[]int, crune *[]rune) error {
	if e.Scope > ScopeWorkspace || e.Mode > ModeRegex {
		return fmt.Errorf("%w: scope or mode out of range", ErrInvalidEntry)
	}
	if e.Mode == ModeRegex {
		return a.addRegex(e)
	}
	norm, _ := normalizeWithMap(e.Term)
	norm = trimSpace(norm)
	if len(norm) == 0 || len(norm) > MaxTermRunes {
		return fmt.Errorf("%w: term empty or longer than %d", ErrInvalidEntry, MaxTermRunes)
	}
	node := int(0)
	for _, r := range norm {
		a.tick()
		nx, ok := a.edges[edgeKey(node, r)]
		if !ok {
			nx = int(len(a.fail))
			a.edges[edgeKey(node, r)] = nx
			a.fail, a.dict, a.head = append(a.fail, 0), append(a.dict, -1), append(a.head, -1)
			*sib, *child = append(*sib, (*child)[node]), append(*child, -1)
			(*child)[node] = nx
			*crune = append(*crune, r)
		}
		node = nx
	}
	idx := int(len(a.entries))
	a.entries = append(a.entries, e)
	a.nlen = append(a.nlen, int(len(norm)))
	a.next = append(a.next, a.head[node])
	a.head[node] = idx
	return nil
}

func (a *Automaton) addRegex(e Entry) error {
	for i := range a.regexes {
		if a.regexes[i].re.String() == e.Term {
			a.regexes[i].entries = append(a.regexes[i].entries, &e)
			return nil
		}
	}
	if len(a.regexes) >= MaxRegexEntries {
		return ErrTooManyRegexp
	}
	re, err := CompileRegex(e.Term)
	if err != nil {
		return err
	}
	a.regexes = append(a.regexes, regexEntry{re: re, entries: []*Entry{&e}})
	return nil
}

func trimSpace(r []rune) []rune {
	for len(r) > 0 && r[0] == ' ' {
		r = r[1:]
	}
	for len(r) > 0 && r[len(r)-1] == ' ' {
		r = r[:len(r)-1]
	}
	return r
}

// link computes failure and dictionary links breadth first.
func (a *Automaton) link(child, sib []int, crune []rune) {
	queue := make([]int, 0, a.nodes)
	for c := child[0]; c >= 0; c = sib[c] {
		queue = append(queue, c)
	}
	for qi := 0; qi < len(queue); qi++ {
		u := queue[qi]
		for c := child[u]; c >= 0; c = sib[c] {
			f := a.fail[u]
			for {
				a.tick()
				if t, ok := a.edges[edgeKey(f, crune[c])]; ok {
					f = t
					break
				}
				if f == 0 {
					break
				}
				f = a.fail[f]
			}
			a.fail[c] = f
			queue = append(queue, c)
		}
		a.setDict(u)
	}
}

func (a *Automaton) setDict(u int) {
	f := a.fail[u]
	if a.head[f] >= 0 {
		a.dict[u] = f
	} else {
		a.dict[u] = a.dict[f]
	}
}
