package customers

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// catalogueKeys reads the payload of one event from the merged catalogue artefact (not a copy) and returns its top-level keys.
func catalogueKeys(t *testing.T, typ string) []string {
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
		if e.Type == typ {
			return splitKeys(e.Payload)
		}
	}
	t.Fatalf("%s is not in the catalogue", typ)
	return nil
}

var tokenRe = regexp.MustCompile("`[^`]*`")

func splitKeys(payload string) (keys []string) {
	for _, tok := range tokenRe.FindAllString(payload, -1) {
		tok = strings.Trim(tok, "`")
		depth, start := 0, 0
		parts := []string{}
		for i, r := range tok + "," {
			switch r {
			case '{', '(':
				depth++
			case '}', ')':
				depth--
			case ',':
				if depth == 0 {
					parts = append(parts, tok[start:min(i, len(tok))])
					start = i + 1
				}
			}
		}
		for _, p := range parts {
			f := strings.Fields(strings.TrimSpace(p))
			if len(f) > 0 && regexp.MustCompile(`^[a-z_]+\??$`).MatchString(f[0]) {
				keys = append(keys, strings.TrimSuffix(f[0], "?"))
			}
		}
	}
	return keys
}

func payloadKeys(t *testing.T, ev events.Event) []string {
	t.Helper()
	raw, err := json.Marshal(ev.Payload)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err = json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	var out []string
	for k, v := range m {
		if string(v) == "null" && k != "demand_revenue" && !strings.HasSuffix(k, "_id") && !slices.Contains([]string{"mode", "assignee_display", "field_choices", "verified_by", "fx_version", "signals", "color"}, k) {
			t.Errorf("%s: key %s is null", ev.Type, k)
		}
		if k != "v" {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}
