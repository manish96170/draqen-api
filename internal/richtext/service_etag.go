package richtext

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Etag is hex(sha256(canonical)[:16]) (32 hex characters) of the canonical stored envelope {"doc":...,"schema":n}, "" for an
// empty doc. Key order and whitespace of d.Doc do not matter; a doc that does not parse is hashed as it is.
func Etag(d Doc) string {
	raw := bytes.TrimSpace(d.Doc)
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	if v, err := parseStrict(raw); err == nil {
		var b bytes.Buffer
		encode(&b, map[string]any{"schema": int64(d.Schema), "doc": v})
		raw = b.Bytes()
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}

// parseStrict decodes one JSON value. It rejects duplicate keys, invalid UTF-8, lone surrogate escapes, NUL characters,
// trailing data and nesting deeper than maxNest.
func parseStrict(in []byte) (any, error) {
	if !utf8.Valid(in) || !surrogatesOK(in) {
		return nil, bad("", codeBadAttr)
	}
	dec := json.NewDecoder(bytes.NewReader(in))
	dec.UseNumber()
	t, err := dec.Token()
	if err != nil {
		return nil, bad("", codeBadAttr)
	}
	v, err := parseVal(dec, t, 0)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, bad("", codeBadAttr)
	}
	return v, nil
}

func parseVal(d *json.Decoder, t json.Token, depth int) (any, error) {
	switch v := t.(type) {
	case json.Delim:
		if depth >= maxNest {
			return nil, bad("", codeTooDeep)
		}
		out, err := parseComposite(d, v == '{', depth)
		if err != nil {
			return nil, err
		}
		if _, err := d.Token(); err != nil {
			return nil, bad("", codeBadAttr)
		}
		return out, nil
	case string:
		if strings.IndexByte(v, 0) >= 0 {
			return nil, bad("", codeBadAttr)
		}
	}
	return t, nil
}

func parseComposite(d *json.Decoder, obj bool, depth int) (any, error) {
	m, arr := map[string]any{}, []any{}
	for d.More() {
		key := ""
		if obj {
			kt, err := d.Token()
			k, ok := kt.(string)
			if _, dup := m[k]; err != nil || !ok || dup || strings.IndexByte(k, 0) >= 0 {
				return nil, bad("", codeBadAttr)
			}
			key = k
		}
		vt, err := d.Token()
		if err != nil {
			return nil, bad("", codeBadAttr)
		}
		v, err := parseVal(d, vt, depth+1)
		if err != nil {
			return nil, err
		}
		m[key], arr = v, append(arr, v)
	}
	if obj {
		return m, nil
	}
	return arr, nil
}

func (w *walker) text(m, out map[string]any, path, parent string) (map[string]any, error) {
	s, ok := m["text"].(string)
	if !ok {
		return nil, bad(path+".text", codeBadAttr)
	}
	marks, err := w.marks(m["marks"], path+".marks", parent == "codeBlock")
	if err != nil || s == "" {
		return nil, err
	}
	out["text"] = s
	if len(marks) > 0 {
		out["marks"] = marks
		for _, mk := range marks {
			if mm := mk.(map[string]any); mm["type"] == "commentAnchor" {
				w.record("mark", uuid.MustParse(mm["attrs"].(map[string]any)["mark_id"].(string)))
			}
		}
	}
	return out, nil
}

// gridFits places the cells of a canonical table on its logical grid (colspan, rowspan): every row must fit maxCols columns.
func gridFits(rows []any) bool {
	occ := make([]int, maxCols) // rows still covered per column
	span := func(a map[string]any, k string) int { n, _ := a[k].(int64); return max(int(n), 1) }
	for _, r := range rows {
		col := 0
		for _, c := range r.(map[string]any)["content"].([]any) {
			a, _ := c.(map[string]any)["attrs"].(map[string]any)
			for ; col < maxCols && occ[col] > 0; col++ {
			}
			cs, rs := span(a, "colspan"), span(a, "rowspan")
			if col+cs > maxCols {
				return false
			}
			for i := col; i < col+cs; i++ {
				occ[i] = max(occ[i], rs)
			}
			col += cs
		}
		for i := range occ {
			occ[i] = max(occ[i]-1, 0)
		}
	}
	return true
}
