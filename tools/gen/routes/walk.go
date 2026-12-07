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
	msgs   []string
	more   int
	file   string
	at     func() string
}

func newWalker(file string) *walker {
	w := &walker{file: file}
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
// Maps are walked in sorted key order, so the first maxWalkErrs problems are the same on every run. It reports whether a cap stopped the walk;
// then only the cap error is added.
func normaliseDoc(file string, doc map[string]any, p *Problems) bool {
	w := newWalker(file)
	w.walk(doc, kRoot)
	switch w.over {
	case "depth":
		p.errf(w.overAt, "document is nested deeper than %d levels", maxWalkDepth)
		return true
	case "nodes":
		p.errf(file, "document has more than %d objects", maxWalkNodes)
		return true
	}
	p.Errors = append(p.Errors, w.msgs...)
	if w.more > 0 {
		p.errf(file, "%d more extension problems not shown", w.more)
	}
	return false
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
	if w.nodes+len(t) > maxWalkNodes { // every entry counts, so the cap will trip: stop before copying or sorting any key
		w.over = "nodes"
		return
	}
	if !sp.names {
		normalise(t, w.at, w)
	}
	keys := make([]string, 0, len(t))
	for key := range t {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		w.entry(sp, key, t[key])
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
