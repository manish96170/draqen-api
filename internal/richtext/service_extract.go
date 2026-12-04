package richtext

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Derived is the result of Normalize. The id lists are unique, in document order; the callers decide whether the files,
// users and issues may be referenced (richtext_bad_file, richtext_bad_mention, richtext_bad_issue_link).
type Derived struct {
	Canonical                                            Doc
	Text                                                 string
	Preview                                              string
	MentionUserIDs, IssueLinkIDs, FileIDs, AnchorMarkIDs []uuid.UUID
}

type idKey struct {
	list string
	id   uuid.UUID
}

var errAttr = errors.New("bad attribute")

// attrs validates the attributes of one node and returns their canonical form (defaults are omitted).
func (w *walker) attrs(typ string, raw any, path string) (map[string]any, error) {
	in, ok := map[string]any{}, true
	if raw != nil {
		in, ok = raw.(map[string]any)
	}
	if !ok {
		return nil, bad(path, codeBadAttr)
	}
	out := map[string]any{}
	for _, k := range sortedKeys(in) {
		v, err := any(nil), errAttr
		if nodes[typ].attrs[k] {
			v, err = w.attr(k, in[k])
		}
		if err != nil {
			return nil, bad(path+"."+k, codeBadAttr)
		}
		if v != nil {
			out[k] = v
		}
	}
	if typ == "taskItem" && out["checked"] == nil {
		out["checked"] = false
	}
	if k, need := required[typ]; need && out[k] == nil {
		return nil, bad(path+"."+k, codeBadAttr)
	}
	return out, nil
}

func (w *walker) attr(key string, v any) (any, error) {
	switch key {
	case "level":
		return intIn(v, 1, 3, 0)
	case "start":
		return intIn(v, 1, 1000000, 1)
	case "colspan", "rowspan":
		return intIn(v, 1, maxCols, 1)
	case "width":
		return intIn(v, 1, 4000, 0)
	case "checked":
		if _, ok := v.(bool); !ok {
			return nil, errAttr
		}
		return v, nil
	case "language":
		return str(v, 20, "+#-")
	case "shortcode":
		return str(v, 64, "_+-")
	case "alt":
		return str(v, 300, "")
	case "label": // validated, never stored: RULE-5 resolves labels per viewer at read time
		_, err := str(v, 300, "")
		return nil, err
	case "file_id", "user_id", "issue_id", "mark_id":
		return w.id(strings.TrimSuffix(key, "_id"), v)
	}
	return nil, errAttr
}

// intIn accepts a plain integer in [lo, hi]; a value equal to dflt (the schema default, 0 = none) is omitted.
func intIn(v any, lo, hi, dflt int64) (any, error) {
	n, ok := v.(json.Number)
	if !ok {
		return nil, errAttr
	}
	i, err := strconv.ParseInt(n.String(), 10, 64)
	if err != nil || i < lo || i > hi {
		return nil, errAttr
	}
	if i == dflt {
		return nil, nil
	}
	return i, nil
}

// str accepts a string of at most max characters; a non-empty extra limits it to [a-z0-9] plus extra. "" is omitted.
func str(v any, max int, extra string) (any, error) {
	s, ok := v.(string)
	if !ok || utf8.RuneCountInString(s) > max {
		return nil, errAttr
	}
	for _, r := range s {
		if extra != "" && !isLowerAlnum(r) && !strings.ContainsRune(extra, r) {
			return nil, errAttr
		}
	}
	if s == "" {
		return nil, nil
	}
	return s, nil
}

// id parses a 36-character UUID, records it once (comment anchors are recorded by the mark that is kept) and returns its
// lowercase form.
func (w *walker) id(list string, v any) (any, error) {
	s, ok := v.(string)
	if !ok || len(s) != 36 {
		return nil, errAttr
	}
	u, err := uuid.Parse(s)
	if err != nil {
		return nil, errAttr
	}
	if list != "mark" {
		w.record(list, u)
	}
	return u.String(), nil
}

func (w *walker) record(list string, u uuid.UUID) {
	if w.seen[idKey{list, u}] {
		return
	}
	w.seen[idKey{list, u}] = true
	dst := map[string]*[]uuid.UUID{"file": &w.d.FileIDs, "user": &w.d.MentionUserIDs, "issue": &w.d.IssueLinkIDs, "mark": &w.d.AnchorMarkIDs}[list]
	*dst = append(*dst, u)
}

func isLowerAlnum(r rune) bool { return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' }
