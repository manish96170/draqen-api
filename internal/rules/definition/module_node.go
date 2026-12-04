package definition

import (
	"fmt"

	"github.com/manish96170/draqen-api/internal/rules"
)

// Visit is one node reached by Walk. Depth is 1 for a top-level step and grows by one for each enclosing then or else.
type Visit struct {
	Path  string
	Node  *rules.Node
	Depth int
}

// Walk visits every node in document order (a node, then its then, then its else). It stops at the first error of fn and
// refuses, with CodeDepth, a node deeper than MaxDepth before descending into it, so its stack use is bounded.
func Walk(steps []rules.Node, fn func(Visit) error) error {
	return walk(steps, "steps", 1, fn)
}

func walk(nodes []rules.Node, prefix string, depth int, fn func(Visit) error) error {
	for i := range nodes {
		n := &nodes[i]
		path := fmt.Sprintf("%s[%d]", prefix, i)
		if depth > MaxDepth {
			return &Error{Code: CodeDepth, Path: path, Detail: fmt.Sprintf("nesting depth %d exceeds %d", depth, MaxDepth)}
		}
		if err := fn(Visit{Path: path, Node: n, Depth: depth}); err != nil {
			return err
		}
		if err := walk(n.Then, path+".then", depth+1, fn); err != nil {
			return err
		}
		if err := walk(n.Else, path+".else", depth+1, fn); err != nil {
			return err
		}
	}
	return nil
}
