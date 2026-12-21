package filter

import (
	"strconv"
	"strings"
)

// Node kinds of the boolean tree the parser builds before the AST is produced (F07 8.4.4): negate pushes NOT down to the leaves.
const (
	kLeaf = iota // a comparator on a field, optionally on a nested field (path)
	kAnd
	kOr
	kNest // a nested filter on a related entity: f:( ... ), f.some:( ... )
	kFree // free text (FTS)
	kWith // several members of one key object: f.with:( ... ); kids are kLeaf and kNest nodes of that key
)

type qnode struct {
	kind       int
	kids       []*qnode
	key, path  string
	op         string
	val        any
	quant      string // kNest: some, every, none, or "" for a plain f:( ... )
	card       string
	ops        []string // operators of the compared field: a negation must stay inside them
	text       string
	neg        bool   // kFree: the term is negated
	rest       *qnode // kWith: the terms on fields of the related entity
	start, end int    // byte span for diagnostics
}

// mkList joins kids under kind, dropping nil kids; zero kids is nil and one kid is itself.
func mkList(kind int, kids []*qnode) *qnode {
	var ks []*qnode
	for _, k := range kids {
		if k != nil {
			ks = append(ks, k)
		}
	}
	switch len(ks) {
	case 0:
		return nil
	case 1:
		return ks[0]
	}
	return &qnode{kind: kind, kids: ks, start: ks[0].start, end: ks[len(ks)-1].end}
}

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// build converts the tree to an AST document (not normalized). Free text terms of one conjunction become one `search` comparator.
func build(n *qnode) AST {
	if n == nil {
		return AST{}
	}
	switch n.kind {
	case kAnd, kOr:
		kids := n.kids
		if n.kind == kAnd {
			kids = mergeFree(kids)
		}
		l := make([]any, 0, len(kids))
		for _, k := range kids {
			l = append(l, map[string]any(build(k)))
		}
		if n.kind == kAnd {
			return AST{"and": l}
		}
		return AST{"or": l}
	case kFree:
		op := "contains"
		if n.neg {
			op = "notContains"
		}
		return AST{"search": map[string]any{op: n.text}}
	case kNest:
		inner := map[string]any{}
		if len(n.kids) > 0 {
			inner = map[string]any(build(n.kids[0]))
		}
		if n.quant == "" {
			return AST{n.key: inner}
		}
		return AST{n.key: map[string]any{n.quant: inner}}
	case kWith:
		obj := map[string]any{}
		for _, k := range n.kids {
			for _, v := range build(k) {
				for ik, iv := range v.(map[string]any) {
					obj[ik] = iv
				}
			}
		}
		if n.rest != nil {
			for k, v := range build(n.rest) {
				obj[k] = v
			}
		}
		return AST{n.key: obj}
	}
	cmp := map[string]any{n.op: n.val}
	if n.path == "" {
		return AST{n.key: cmp}
	}
	return AST{n.key: map[string]any{n.path: cmp}}
}

// mergeFree joins the free text terms of a conjunction into one web-search string at the position of the first (F07 8.4.2): negated
// terms become -term.
func mergeFree(kids []*qnode) []*qnode {
	count := 0
	for _, k := range kids {
		if k.kind == kFree {
			count++
		}
	}
	if count < 2 {
		return kids
	}
	var out []*qnode
	var parts []string
	at := -1
	for _, k := range kids {
		if k.kind != kFree {
			out = append(out, k)
			continue
		}
		if at < 0 {
			at = len(out)
			out = append(out, nil)
		}
		t := k.text
		if k.neg {
			t = "-" + t
		}
		parts = append(parts, t)
	}
	out[at] = &qnode{kind: kFree, text: strings.Join(parts, " ")}
	return out
}

func numText(f float64) string {
	if f == 0 {
		return "0"
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}
