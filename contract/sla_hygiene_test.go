package contract

import (
	"regexp"
	"strings"
	"testing"
)

var slaSecretField = regexp.MustCompile(`(?i)secret|token|password|private_key|key_hash`)

// F15 carries no secret and no URL field; the ICS file is referenced by id and the ICS text is bounded.
func TestSlaSchemasNeverExposeSecrets(t *testing.T) {
	comps, _ := load(t, "sla.yaml")["components"].(map[string]any)
	schemas, _ := comps["schemas"].(map[string]any)
	if len(schemas) == 0 {
		t.Fatal("sla.yaml: no schemas")
	}
	for name, s := range schemas {
		props := map[string]any{}
		collectProps(s, props)
		for field := range props {
			if slaSecretField.MatchString(field) {
				t.Errorf("%s.%s looks like a secret", name, field)
			}
		}
	}
}

func TestSlaRedefinesNoSharedComponent(t *testing.T) {
	doc := load(t, "sla.yaml")
	comps, _ := doc["components"].(map[string]any)
	schemas, _ := comps["schemas"].(map[string]any)
	for _, name := range []string{"Problem", "PageInfo", "PublishResult"} {
		if _, bad := schemas[name]; bad {
			t.Errorf("schema %s is shared or owned by another fragment: use the common.yaml reference or a prefix", name)
		}
	}
	if _, ok := schemas["SlaPublishResult"]; !ok {
		t.Error("SlaPublishResult missing")
	}
	if _, bad := comps["securitySchemes"]; bad {
		t.Error("securitySchemes belong to _base.yaml")
	}
	if _, bad := comps["responses"]; bad {
		t.Error("error responses belong to common.yaml")
	}
	if doc["x-draqen-stability"] != "designed" {
		t.Error("x-draqen-stability must be designed until the handlers exist")
	}
}

// Every string a client can send is bounded: a maxLength, an enum, a const or a format that bounds it.
func TestSlaRequestStringsAreBounded(t *testing.T) {
	doc := load(t, "sla.yaml")
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	seen := map[string]bool{}
	var walk func(where string, v any)
	walk = func(where string, v any) {
		m, ok := v.(map[string]any)
		if !ok {
			return
		}
		if ref, ok := m["$ref"].(string); ok {
			name := strings.TrimPrefix(ref, "#/components/schemas/")
			if s, local := schemas[name]; local && !seen[name] && strings.HasPrefix(ref, "#/") {
				seen[name] = true
				walk(name, s)
			}
			return
		}
		if isStringSchema(m) && m["maxLength"] == nil && m["enum"] == nil && m["const"] == nil && m["format"] == nil {
			t.Errorf("%s: unbounded string in a request", where)
		}
		for k, c := range m {
			switch k {
			case "properties":
				for pk, pv := range c.(map[string]any) {
					walk(where+"."+pk, pv)
				}
			case "items", "additionalProperties":
				walk(where+"[]", c)
			case "oneOf", "allOf", "anyOf":
				for _, e := range c.([]any) {
					walk(where, e)
				}
			}
		}
	}
	for p, item := range doc["paths"].(map[string]any) {
		for _, m := range httpMethods {
			op, ok := item.(map[string]any)[m].(map[string]any)
			if !ok {
				continue
			}
			if rb, ok := op["requestBody"].(map[string]any); ok {
				walk(m+" "+p, rb["content"].(map[string]any)["application/json"].(map[string]any)["schema"])
			}
			params, _ := op["parameters"].([]any)
			for _, q := range params {
				if pm := q.(map[string]any); pm["in"] == "query" && pm["schema"] != nil {
					walk(m+" "+p+" ?"+pm["name"].(string), pm["schema"])
				}
			}
		}
	}
}

func isStringSchema(m map[string]any) bool {
	switch ty := m["type"].(type) {
	case string:
		return ty == "string"
	case []any:
		for _, e := range ty {
			if e == "string" {
				return true
			}
		}
	}
	return false
}
