package merge

import (
	"reflect"
	"sort"
	"strings"
)

type merger struct {
	refs    refs
	c       *collector
	comps   map[string]map[string]any
	origins map[string]origin
	pathSec *section
	hookSec *section
	ids     map[string]string
	ops     []opRec
	tags    map[string]any
}

// Result is the merged contract.
type Result struct {
	Doc map[string]any
	Ops []opRec
}

// Merge combines the fragments (in the order Load returns them) into one document, or returns every problem found.
func Merge(frags []Fragment) (*Result, error) {
	c := &collector{}
	byFile := make(map[string]Fragment, len(frags))
	for _, f := range frags {
		byFile[f.File] = f
	}
	m := &merger{refs: refs{byFile, c}, c: c, comps: map[string]map[string]any{}, origins: map[string]origin{},
		pathSec: newSection(KindPath), hookSec: newSection(KindWebhook), ids: map[string]string{}, tags: map[string]any{}}
	for _, f := range frags {
		m.paths(f)
		m.components(f)
		m.addTags(f)
	}
	doc := m.document(frags[0])
	m.checkSecurity(doc)
	comps, _ := doc["components"].(map[string]any)
	aliasCycles(comps, c)
	checkOverrides(doc, c)
	checkSchemaKeywords(doc, c)
	checkLocalURIs(doc, c)
	for _, p := range Validate(doc, "merged") {
		c.add(p.Code, "%s", p.Detail)
	}
	if ps := c.list(); len(ps) > 0 {
		return nil, ps
	}
	sort.Slice(m.ops, func(i, j int) bool { return m.ops[i].id < m.ops[j].id })
	return &Result{Doc: doc, Ops: m.ops}, nil
}

func (m *merger) document(base Fragment) map[string]any {
	doc := map[string]any{"openapi": base.Doc["openapi"], "info": base.Doc["info"]}
	for _, k := range []string{"servers", "security"} {
		if v, ok := base.Doc[k]; ok {
			doc[k] = v
		}
	}
	if len(m.tags) > 0 {
		names := sortedKeys(m.tags)
		tags := make([]any, 0, len(names))
		for _, n := range names {
			tags = append(tags, m.tags[n])
		}
		doc["tags"] = tags
	}
	doc["paths"] = m.pathSec.doc()
	if len(m.hookSec.items) > 0 {
		doc["webhooks"] = m.hookSec.doc()
	}
	comps := make(map[string]any, len(m.comps))
	for k, v := range m.comps {
		comps[k] = v
	}
	doc["components"] = comps
	return doc
}

func (m *merger) addTags(f Fragment) {
	tags, _ := f.Doc["tags"].([]any)
	for _, t := range tags {
		tag, _ := t.(map[string]any)
		name, _ := tag["name"].(string)
		if prev, ok := m.tags[name]; ok && !reflect.DeepEqual(prev, tag) {
			m.c.add(CodeTagConflict, "%s in %s", name, f.File)
		} else if !ok && name != "" {
			m.tags[name] = tag
		}
	}
}

func (m *merger) checkSecurity(doc map[string]any) {
	comps, _ := doc["components"].(map[string]any)
	schemes, _ := comps["securitySchemes"].(map[string]any)
	check := func(sec any, where string) {
		reqs, _ := sec.([]any)
		for _, r := range reqs {
			req, _ := r.(map[string]any)
			for name := range req {
				if _, ok := schemes[name]; !ok {
					m.c.add(CodeSecurityUndefined, "%s in %s", name, where)
				}
			}
		}
	}
	check(doc["security"], "global security")
	for _, rec := range m.ops {
		if sec, ok := rec.op["security"]; ok {
			check(sec, strings.ToUpper(rec.method)+" "+rec.path)
		}
	}
}

func (s *section) doc() map[string]any {
	out := make(map[string]any, len(s.items))
	for p, item := range s.items {
		out[p] = item
	}
	return out
}
