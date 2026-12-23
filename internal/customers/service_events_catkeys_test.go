package customers

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// field is one key of a catalogue payload. Nested is set when the catalogue declares an inline object (`contact {id, ...}`).
type field struct {
	Name     string
	Optional bool
	Nested   map[string]*field
}

type spec struct {
	Fields map[string]*field
	// Alt is true for `a …` / `b`: the row lists alternative payloads, so no key is required on its own.
	Alt bool
}

var (
	segRe  = regexp.MustCompile("`[^`]*`")
	nameRe = regexp.MustCompile(`^([a-z_]+)(\?)?`)
)

// catalogueSpec reads one event of the merged catalogue artefact (not a copy) and parses its payload column, including inline nested objects.
func catalogueSpec(t *testing.T, typ string) spec {
	t.Helper()
	raw, err := os.ReadFile("../../catalogs-snapshot/events.merged.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Events []struct{ Type, Payload string } `yaml:"events"`
	}
	if err = yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, e := range doc.Events {
		if e.Type != typ {
			continue
		}
		s := spec{Fields: map[string]*field{}, Alt: strings.Contains(e.Payload, "` / `")}
		for _, seg := range segRe.FindAllString(e.Payload, -1) {
			for k, f := range parseFields(strings.Trim(seg, "`")) {
				s.Fields[k] = f
			}
		}
		return s
	}
	t.Fatalf("%s is not in the catalogue", typ)
	return spec{}
}

func splitTop(s string) (parts []string) {
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '{', '(':
			depth++
		case '}', ')':
			depth--
		case ',':
			if depth == 0 {
				parts, start = append(parts, s[start:i]), i+1
			}
		}
	}
	return append(parts, s[start:])
}

func parseFields(s string) map[string]*field {
	out := map[string]*field{}
	for _, p := range splitTop(s) {
		p = strings.TrimSpace(p)
		m := nameRe.FindStringSubmatch(p)
		if m == nil {
			continue
		}
		f := &field{Name: m[1], Optional: m[2] == "?" || strings.HasSuffix(p, "?")}
		if i, j := strings.Index(p, "{"), strings.LastIndex(p, "}"); i >= 0 && j > i && !strings.HasPrefix(strings.TrimSpace(p[len(m[0]):]), "enum") {
			f.Nested = parseFields(p[i+1 : j])
			f.Optional = f.Optional || strings.HasSuffix(strings.TrimSpace(p), "?")
		}
		out[f.Name] = f
	}
	return out
}

func payloadMap(t *testing.T, payload any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err = json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "v")
	return m
}

// checkObject compares an emitted object with the catalogue fields: no key beyond the catalogue and allow, every non-optional key present and not null
// (optional keys may be null or omitted), and nested objects checked the same way.
func checkObject(t *testing.T, where string, got map[string]any, want map[string]*field, allow []string, alt bool) {
	t.Helper()
	for k, v := range got {
		f, ok := want[k]
		if !ok {
			if !slices.Contains(allow, k) {
				t.Errorf("%s: key %q is not in the catalogue or the addendum allowlist", where, k)
			}
			continue
		}
		if o, isObj := v.(map[string]any); isObj && f.Nested != nil {
			checkObject(t, where+"."+k, o, f.Nested, nil, false)
		}
	}
	for k, f := range want {
		if v, present := got[k]; !alt && !f.Optional && (!present || v == nil) {
			t.Errorf("%s: required key %q is missing or null", where, k)
		}
	}
	if alt && len(got) == 0 {
		t.Errorf("%s: empty payload", where)
	}
}
