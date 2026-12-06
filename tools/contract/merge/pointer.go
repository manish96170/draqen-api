package merge

import (
	"net/url"
	"strconv"
	"strings"
)

// pointerSegments splits a JSON pointer ("/a/b") into its raw segments. The empty pointer has none.
func pointerSegments(ptr string) []string {
	if ptr == "" {
		return nil
	}
	return strings.Split(strings.TrimPrefix(ptr, "/"), "/")
}

// unescape reads one segment of a JSON pointer in a URI fragment: percent-decoding first, then ~1 and ~0; any other ~ is invalid.
func unescape(seg string) (string, bool) {
	seg, err := url.PathUnescape(seg)
	if err != nil {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < len(seg); i++ {
		if seg[i] != '~' {
			b.WriteByte(seg[i])
			continue
		}
		if i+1 >= len(seg) || (seg[i+1] != '0' && seg[i+1] != '1') {
			return "", false
		}
		b.WriteString(map[byte]string{'0': "~", '1': "/"}[seg[i+1]])
		i++
	}
	return b.String(), true
}

// resolvePointer follows ptr below doc through mappings and arrays. An array index is a canonical non-negative integer in range;
// "-" is never valid.
func resolvePointer(doc any, ptr string) (any, bool) {
	if ptr != "" && ptr[0] != '/' {
		return nil, false
	}
	for _, raw := range pointerSegments(ptr) {
		seg, ok := unescape(raw)
		if !ok {
			return nil, false
		}
		switch t := doc.(type) {
		case map[string]any:
			if doc, ok = t[seg]; !ok {
				return nil, false
			}
		case []any:
			i, err := strconv.Atoi(seg)
			if err != nil || i < 0 || i >= len(t) || strconv.Itoa(i) != seg {
				return nil, false
			}
			doc = t[i]
		default:
			return nil, false
		}
	}
	return doc, true
}

func pointerExists(doc any, ptr string) bool {
	_, ok := resolvePointer(doc, ptr)
	return ok
}

// refsIn calls into for every reference below v: each $ref string and each discriminator.mapping value (a bare name is the schema
// of that name).
func refsIn(v any, into func(string)) {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			switch s, isStr := x.(string); {
			case isStr && k == "$ref":
				into(s)
			case k == "discriminator":
				mappingRefs(x, into)
				refsIn(x, into)
			default:
				refsIn(x, into)
			}
		}
	case []any:
		for _, x := range t {
			refsIn(x, into)
		}
	}
}

func mappingRefs(d any, into func(string)) {
	dm, _ := d.(map[string]any)
	mapping, _ := dm["mapping"].(map[string]any)
	for _, v := range mapping {
		s, ok := v.(string)
		switch {
		case !ok:
		case strings.HasPrefix(s, "#"):
			into(s)
		case !strings.ContainsAny(s, "/.:"):
			into("#/components/schemas/" + escape(s))
		}
	}
}

// escape encodes one name as a JSON pointer segment in a URI fragment (the inverse of unescape).
func escape(name string) string {
	return strings.NewReplacer("%", "%25", "~", "~0", "/", "~1").Replace(name)
}

// componentKey reads "#/components/<kind>/<name>[/...]" with decoded segments.
func componentKey(ref string) (kind, name string, ok bool) {
	ptr, found := strings.CutPrefix(ref, "#")
	segs := pointerSegments(ptr)
	if !found || len(segs) < 3 || ptr[0] != '/' {
		return "", "", false
	}
	var parts [3]string
	for i := range parts {
		if parts[i], ok = unescape(segs[i]); !ok {
			return "", "", false
		}
	}
	return parts[1], parts[2], parts[0] == "components"
}
