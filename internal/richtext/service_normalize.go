package richtext

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

type walker struct {
	prof  Profile
	nodes int
	d     *Derived
	seen  map[idKey]bool
}

// Normalize validates, sanitises and canonicalises a {schema:1, doc} envelope in one pass without touching a database. It
// raises richtext_unknown_node, _unknown_mark, _bad_attr, _too_deep, _too_large and _bad_link; the ids of files, mentions
// and issue links are returned for the caller's workspace checks.
func Normalize(in []byte, o Options) (Derived, error) {
	if o.Profile < ProfileIssueField || o.Profile > ProfileDocument {
		return Derived{}, errors.New("richtext: unknown profile")
	}
	if len(in) > maxJSON || (o.MaxBytes > 0 && len(in) > o.MaxBytes) {
		return Derived{}, bad("", codeTooLarge)
	}
	v, err := parseStrict(in)
	if err != nil {
		return Derived{}, err
	}
	env, ok := v.(map[string]any)
	if !ok {
		return Derived{}, bad("", codeBadAttr)
	}
	for _, k := range sortedKeys(env) {
		if k != "schema" && k != "doc" {
			return Derived{}, bad(k, codeBadAttr)
		}
	}
	if n, _ := env["schema"].(json.Number); n.String() != "1" {
		return Derived{}, bad("schema", codeBadAttr)
	}
	raw, present := env["doc"]
	if !present {
		return Derived{}, bad("doc", codeBadAttr)
	}
	d := Derived{Canonical: Doc{Schema: 1}}
	w := &walker{prof: o.Profile, d: &d, seen: map[idKey]bool{}}
	if m, ok := raw.(map[string]any); raw == nil {
		return d, nil
	} else if !ok || m["type"] != "doc" {
		return Derived{}, bad("doc.type", codeBadAttr)
	}
	root, err := w.node(raw, "doc", "", 1)
	if err != nil {
		return Derived{}, err
	}
	if root == nil {
		return d, nil
	}
	d.Text = textOf(root)
	if len(d.Text) > maxText {
		return Derived{}, bad("doc", codeTooLarge)
	}
	d.Preview = preview(d.Text)
	var b bytes.Buffer
	if encode(&b, root); wireSize(b.Bytes()) > maxJSON {
		return Derived{}, bad("doc", codeTooLarge)
	}
	d.Canonical.Doc = b.Bytes()
	return d, nil
}

// node validates one node against schema v1 and returns its canonical map; nil means the node vanishes (an empty text node,
// or an empty doc).
func (w *walker) node(v any, path, parent string, depth int) (map[string]any, error) {
	if depth > maxDepth {
		return nil, bad(path, codeTooDeep)
	}
	if w.nodes++; w.nodes > maxNodes {
		return nil, bad(path, codeTooLarge)
	}
	m, ok := v.(map[string]any)
	typ, _ := m["type"].(string)
	sp, known := nodes[typ]
	if !ok {
		return nil, bad(path, codeBadAttr)
	}
	if !known || (parent != "" && !nodes[parent].kids[typ]) {
		return nil, bad(path, codeUnknownNode)
	}
	if err := w.keys(m, typ, sp, path); err != nil {
		return nil, err
	}
	out := map[string]any{"type": typ}
	attrs, err := w.attrs(typ, m["attrs"], path+".attrs")
	if err != nil {
		return nil, err
	}
	if len(attrs) > 0 {
		out["attrs"] = attrs
	}
	if typ == "text" {
		return w.text(m, out, path, parent)
	}
	return w.container(m, out, typ, sp, path, depth)
}

func (w *walker) container(m, out map[string]any, typ string, sp spec, path string, depth int) (map[string]any, error) {
	raw, has := m["content"]
	arr, isArr := raw.([]any)
	if has && !isArr {
		return nil, bad(path+".content", codeBadAttr)
	}
	if (needsContent[typ] && len(arr) == 0) || (typ == "table" && len(arr) > maxRows) || (typ == "tableRow" && len(arr) > maxCols) {
		code := codeBadAttr
		if len(arr) > 0 {
			code = codeTooLarge
		}
		return nil, bad(path+".content", code)
	}
	var kids []any
	for i, c := range arr {
		k, err := w.node(c, fmt.Sprintf("%s.content[%d]", path, i), typ, depth+1)
		if err != nil {
			return nil, err
		}
		if k != nil {
			kids = append(kids, k)
		}
	}
	if sp.first != "" && len(kids) > 0 && kids[0].(map[string]any)["type"] != sp.first {
		return nil, bad(path+".content[0]", codeUnknownNode)
	}
	if kids = mergeText(kids); typ == "table" && gridCode(kids) != "" {
		return nil, bad(path+".content", gridCode(kids))
	}
	if typ == "doc" {
		for len(kids) > 0 && isEmptyPara(kids[len(kids)-1]) {
			kids = kids[:len(kids)-1]
		}
		if len(kids) == 0 {
			return nil, nil
		}
	}
	if len(kids) > 0 {
		out["content"] = kids
	}
	return out, nil
}
