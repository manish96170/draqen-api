package validate

import (
	"fmt"
	"sort"
)

type collector struct {
	errs, warns []Item
	fault       error
}

// internal records a condition that is not a public code (RULE 1 of the table): the first one wins, the result fails closed.
func (c *collector) internal(format string, a ...any) {
	if c.fault == nil {
		c.fault = fmt.Errorf("validate: "+format, a...)
	}
}

func (c *collector) err(code, path string, params map[string]any) {
	c.errs = append(c.errs, Item{Code: code, Path: path, Params: params})
}

func (c *collector) warn(code, path string, params map[string]any) {
	c.warns = append(c.warns, Item{Code: code, Path: path, Params: params})
}

// Run validates a draft document: structure (RULE-1, 2), edge endpoints, ACL (RULE-11), gates (RULE-27), strict reachability (RULE-12) and the
// references of removed statuses. The result is deterministic: items are ordered by path, then code.
func Run(in Input) Result {
	c := &collector{}
	checkStatuses(c, in.Draft)
	checkEdges(c, in.Draft)
	checkACL(c, in.Draft, in.Facts)
	checkGates(c, in.Draft, in.Facts)
	checkReach(c, in.Draft, in.Facts)
	checkRemoved(c, in)
	gates := 0
	for _, t := range in.Draft.Transitions {
		gates += len(t.Gates)
	}
	sortItems(c.errs)
	sortItems(c.warns)
	return Result{
		OK: len(c.errs) == 0 && c.fault == nil, Fault: c.fault, Errors: nonNil(c.errs), Warnings: nonNil(c.warns),
		Stats: map[string]int{"statuses": len(in.Draft.Statuses), "transitions": len(in.Draft.Transitions), "gates": gates},
	}
}

func nonNil(in []Item) []Item {
	if in == nil {
		return []Item{}
	}
	return in
}

func sortItems(in []Item) {
	sort.SliceStable(in, func(i, j int) bool {
		if in[i].Path != in[j].Path {
			return in[i].Path < in[j].Path
		}
		return in[i].Code < in[j].Code
	})
}
