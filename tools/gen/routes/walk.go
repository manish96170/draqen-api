package main

import (
	"fmt"
	"sort"
	"strings"
)

const (
	maxWalkDepth = 100
	maxWalkNodes = 500000
	maxWalkErrs  = 100
)

type seg struct {
	key string
	idx int // >= 0 for a list element
}

type walker struct {
	path   []seg
	nodes  int
	over   string // "", "depth" or "nodes"
	overAt string
	sorted bool
	msgs   []string
	more   int
	file   string
	at     func() string
}

func newWalker(file string, sorted bool) *walker {
	w := &walker{file: file, sorted: sorted}
	w.at = w.loc
	return w
}

func (w *walker) loc() string {
	var b strings.Builder
	b.WriteString(w.file)
	for _, s := range w.path {
		if s.idx >= 0 {
			fmt.Fprintf(&b, "[%d]", s.idx)
		} else {
			b.WriteString(" " + s.key)
		}
	}
	return b.String()
}

func (w *walker) report(at func() string, format string, a ...any) {
	if len(w.msgs) >= maxWalkErrs {
		w.more++
		return
	}
	w.msgs = append(w.msgs, at()+": "+fmt.Sprintf(format, a...))
}

// visit counts one node and stops the walk at the depth or node cap.
func (w *walker) visit() bool {
	if w.over != "" {
		return false
	}
	w.nodes++
	if len(w.path) > maxWalkDepth {
		w.over, w.overAt = "depth", w.loc()
	} else if w.nodes > maxWalkNodes {
		w.over = "nodes"
	}
	return w.over == ""
}

// normaliseDoc validates every extension key of a document: operations, nested callbacks and webhooks, and components.
func normaliseDoc(file string, doc map[string]any, p *Problems) {
	w := newWalker(file, false)
	w.walk(doc, kRoot)
	if w.over != "" {
		w = newWalker(file, true) // a sorted second pass makes the reported location deterministic
		w.walk(doc, kRoot)
		if w.over == "depth" {
			p.errf(w.overAt, "document is nested deeper than %d levels", maxWalkDepth)
		} else {
			p.errf(file, "document has more than %d objects", maxWalkNodes)
		}
		return
	}
	p.Errors = append(p.Errors, w.msgs...)
	if w.more > 0 {
		p.errf(file, "%d more extension problems not shown", w.more)
	}
}

func (w *walker) walk(node any, k kind) {
	switch t := node.(type) {
	case map[string]any:
		w.object(t, k)
	case []any:
		child := k
		if sp := specs[k]; sp != nil && sp.array {
			child = sp.child
		}
		for i, v := range t {
			if !w.visit() {
				return
			}
			w.path = append(w.path, seg{idx: i})
			w.walk(v, child)
			w.path = w.path[:len(w.path)-1]
		}
	}
}

func (w *walker) object(t map[string]any, k kind) {
	sp := specs[k]
	if sp == nil || sp.array {
		return
	}
	if !sp.names {
		normalise(t, w.at, w)
	}
	if w.sorted {
		keys := make([]string, 0, len(t))
		for key := range t {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			w.entry(sp, key, t[key])
		}
		return
	}
	for key, v := range t {
		w.entry(sp, key, v)
		if w.over != "" {
			return
		}
	}
}

func (w *walker) entry(sp *spec, key string, v any) {
	if !w.visit() {
		return
	}
	w.path = append(w.path, seg{key: key, idx: -1})
	defer func() { w.path = w.path[:len(w.path)-1] }()
	switch {
	case sp.names:
		w.walk(v, sp.child)
	case sp.ext && isExt(key):
		if sp.noExt {
			w.report(w.at, "extensions are not allowed on the paths object")
		}
	case sp.ext:
		if sp.prefix != "" && !strings.HasPrefix(key, sp.prefix) {
			w.report(w.at, "paths key must start with / or x-")
			return
		}
		w.walk(v, sp.child)
	default:
		if child, ok := sp.fields[key]; ok {
			w.walk(v, child)
		}
	}
}
