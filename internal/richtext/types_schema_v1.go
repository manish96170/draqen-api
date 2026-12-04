package richtext

import (
	"encoding/json"
	"fmt"
	"sort"
)

// Doc is the stored envelope of a rich text field (RULE-1: only {schema:1, doc}).
type Doc struct {
	Schema int             `json:"schema"`
	Doc    json.RawMessage `json:"doc"`
}

// Profile selects the rules of one editor surface.
type Profile int

// Profiles of F05 section 8.1. The zero value is not a profile.
const (
	ProfileIssueField Profile = iota + 1
	ProfileComment
	ProfileDocument
)

// Options configures Normalize. MaxBytes lowers the input cap (0 = the 2 MiB default). Visibility is reserved for the
// callers' workspace checks: the package does not read it.
type Options struct {
	Profile    Profile
	Visibility string
	MaxBytes   int
}

type spec struct {
	kids  map[string]bool
	first string
	attrs map[string]bool
}

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

var (
	blockSet  = set("paragraph", "heading", "bulletList", "orderedList", "taskList", "blockquote", "codeBlock", "horizontalRule", "table", "image")
	cellSet   = set("paragraph", "heading", "bulletList", "orderedList", "taskList", "blockquote", "codeBlock", "horizontalRule", "image")
	inlineSet = set("text", "hardBreak", "mention", "issueLink", "emoji", "image")
	cell      = spec{kids: cellSet, attrs: set("colspan", "rowspan")}
)

var nodes = map[string]spec{
	"doc":            {kids: blockSet},
	"paragraph":      {kids: inlineSet},
	"heading":        {kids: inlineSet, attrs: set("level")},
	"bulletList":     {kids: set("listItem")},
	"orderedList":    {kids: set("listItem"), attrs: set("start")},
	"taskList":       {kids: set("taskItem")},
	"listItem":       {kids: blockSet, first: "paragraph"},
	"taskItem":       {kids: blockSet, first: "paragraph", attrs: set("checked")},
	"blockquote":     {kids: blockSet},
	"codeBlock":      {kids: set("text"), attrs: set("language")},
	"horizontalRule": {},
	"hardBreak":      {},
	"table":          {kids: set("tableRow")},
	"tableRow":       {kids: set("tableCell", "tableHeader")},
	"tableCell":      cell,
	"tableHeader":    cell,
	"image":          {attrs: set("file_id", "alt", "width")},
	"mention":        {attrs: set("user_id", "label")},
	"issueLink":      {attrs: set("issue_id", "label")},
	"emoji":          {attrs: set("shortcode")},
	"text":           {},
}

// needsContent lists the nodes whose content model is "+" (at least one child).
var needsContent = set("bulletList", "orderedList", "taskList", "listItem", "taskItem", "blockquote", "table", "tableRow", "tableCell", "tableHeader")

// required attributes per node type.
var required = map[string]string{"heading": "level", "image": "file_id", "mention": "user_id", "issueLink": "issue_id", "emoji": "shortcode"}

// markRank is the fixed mark order of the canonical form.
var markRank = map[string]int{"bold": 0, "italic": 1, "strike": 2, "code": 3, "link": 4, "commentAnchor": 5}

// marks validates the marks of a text node and returns them sorted and unique. A commentAnchor is checked everywhere but
// kept only in ProfileIssueField (stripped, not rejected, elsewhere).
func (w *walker) marks(raw any, path string, inCode bool) ([]any, error) {
	arr, ok := raw.([]any)
	if raw != nil && !ok {
		return nil, bad(path, codeBadAttr)
	}
	if inCode && len(arr) > 0 {
		return nil, bad(path+"[0]", codeUnknownMark)
	}
	byType := map[string]map[string]any{}
	for i, r := range arr {
		p := fmt.Sprintf("%s[%d]", path, i)
		m, _ := r.(map[string]any)
		typ, _ := m["type"].(string)
		if _, known := markRank[typ]; !known {
			return nil, bad(p, codeUnknownMark)
		}
		for _, k := range sortedKeys(m) {
			if k != "type" && k != "attrs" {
				return nil, bad(p+"."+k, codeBadAttr)
			}
		}
		cm := map[string]any{"type": typ}
		if a, err := w.markAttrs(typ, m["attrs"], p+".attrs"); err != nil {
			return nil, err
		} else if a != nil {
			cm["attrs"] = a
		}
		if typ == "commentAnchor" && w.prof != ProfileIssueField {
			continue
		}
		if prev, dup := byType[typ]; dup && fmt.Sprint(prev) != fmt.Sprint(cm) {
			return nil, bad(p, codeBadAttr)
		}
		byType[typ] = cm
	}
	out := make([]any, 0, len(byType))
	for _, m := range byType {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool {
		return markRank[out[i].(map[string]any)["type"].(string)] < markRank[out[j].(map[string]any)["type"].(string)]
	})
	return out, nil
}

func (w *walker) keys(m map[string]any, typ string, sp spec, path string) error {
	for _, k := range sortedKeys(m) {
		switch {
		case k == "type" || k == "attrs":
		case k == "text" && typ == "text":
		case k == "marks" && typ == "text":
		case k == "marks":
			return bad(path+".marks", codeUnknownMark)
		case k == "content" && sp.kids != nil:
		default:
			return bad(path+"."+k, codeBadAttr)
		}
	}
	return nil
}
