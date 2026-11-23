package router

import (
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// ErrBadPath is returned by Lookup for a path parameter with an invalid escape.
var ErrBadPath = errors.New("router: invalid path escape")

type leaf struct {
	names  []string
	routes map[string]*Route
}

type node struct {
	static map[string]*node
	param  *node
	name   string
	leaf   *leaf
}

// Table is the immutable radix (segment trie) lookup built once from the generated routes. Static segments win over parameters.
// Paths are matched exactly: no trailing-slash or case folding, an empty segment never matches a parameter.
type Table struct{ root *node }

func newNode() *node { return &node{} }

// NewTable fails on a malformed pattern, a duplicate method and pattern, a duplicate operation id or two parameter names at one position.
func NewTable(routes []Route) (*Table, error) {
	rs := cloneRoutes(routes)
	ptrs := make([]*Route, len(rs))
	for i := range rs {
		ptrs[i] = &rs[i]
	}
	return newTable(ptrs)
}

func newTable(routes []*Route) (*Table, error) {
	t, seen := &Table{root: newNode()}, map[string]bool{}
	for _, rt := range routes {
		if seen[rt.OperationID] {
			return nil, fmt.Errorf("router: duplicate operation id %q", rt.OperationID)
		}
		seen[rt.OperationID] = true
		if err := t.add(rt); err != nil {
			return nil, err
		}
	}
	return t, nil
}

func (t *Table) add(rt *Route) error {
	if !strings.HasPrefix(rt.Pattern, "/") || rt.Method == "" {
		return fmt.Errorf("router: bad route %s %q", rt.Method, rt.Pattern)
	}
	n, names := t.root, []string(nil)
	for _, seg := range strings.Split(rt.Pattern[1:], "/") {
		if strings.ContainsAny(seg, "{}") {
			name, ok := strings.CutSuffix(strings.TrimPrefix(seg, "{"), "}")
			if !ok || !strings.HasPrefix(seg, "{") || name == "" || strings.ContainsAny(name, "{}") {
				return fmt.Errorf("router: bad parameter segment %q in %q", seg, rt.Pattern)
			}
			if n.param == nil {
				n.param, n.name = newNode(), name
			} else if n.name != name {
				return fmt.Errorf("router: parameter {%s} conflicts with {%s} in %q", name, n.name, rt.Pattern)
			}
			names, n = append(names, name), n.param
			continue
		}
		if n.static == nil {
			n.static = map[string]*node{}
		}
		if n.static[seg] == nil {
			n.static[seg] = newNode()
		}
		n = n.static[seg]
	}
	if n.leaf == nil {
		n.leaf = &leaf{names: names, routes: map[string]*Route{}}
	}
	if n.leaf.routes[rt.Method] != nil {
		return fmt.Errorf("router: duplicate route %s %s", rt.Method, rt.Pattern)
	}
	n.leaf.routes[rt.Method] = rt
	return nil
}

// Lookup takes the escaped URL path. A nil route with allow set is a 405 (allow is sorted); both nil is a 404. The path is resolved first
// (static segments beat parameters, with fallback only when a static branch has no leaf), then the method picks the route of that leaf.
// The returned route is a private copy.
func (t *Table) Lookup(method, path string) (rt *Route, params map[string]string, allow []string, err error) {
	rt, params, allow, err = t.lookup(method, path)
	return rt.clone(), params, allow, err
}

func (t *Table) lookup(method, path string) (rt *Route, params map[string]string, allow []string, err error) {
	if !strings.HasPrefix(path, "/") {
		return nil, nil, nil, nil
	}
	var vals [8]string
	l, vs := walk(t.root, strings.Split(path[1:], "/"), vals[:0])
	if l == nil {
		return nil, nil, nil, nil
	}
	if l.routes[method] == nil {
		for m := range l.routes {
			allow = append(allow, m)
		}
		sort.Strings(allow)
		return nil, nil, allow, nil
	}
	if len(vs) > 0 {
		params = make(map[string]string, len(vs))
		for i, v := range vs {
			u, e := url.PathUnescape(v)
			if e != nil {
				return nil, nil, nil, ErrBadPath
			}
			params[l.names[i]] = u
		}
	}
	return l.routes[method], params, nil, nil
}

func walk(n *node, segs []string, vals []string) (*leaf, []string) {
	if len(segs) == 0 {
		return n.leaf, vals
	}
	if c := n.static[segs[0]]; c != nil {
		if l, v := walk(c, segs[1:], vals); l != nil {
			return l, v
		}
	}
	if n.param != nil && segs[0] != "" {
		return walk(n.param, segs[1:], append(vals, segs[0]))
	}
	return nil, nil
}
