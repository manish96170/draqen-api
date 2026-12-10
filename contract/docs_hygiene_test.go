package contract

import (
	"regexp"
	"strings"
	"testing"
)

var docsSecretField = regexp.MustCompile(`(?i)secret|token|password|private_key|key_hash`)

// docsSecretFields lists the fields that match the pattern and are safe: token_prefix is the display prefix of a share link, never the token.
var docsSecretFields = map[string]bool{"token_prefix": true}

func TestDocsSchemasNeverExposeSecrets(t *testing.T) {
	comps, _ := load(t, "docs.yaml")["components"].(map[string]any)
	schemas, _ := comps["schemas"].(map[string]any)
	if len(schemas) == 0 {
		t.Fatal("docs.yaml: no schemas")
	}
	for name, s := range schemas {
		props := map[string]any{}
		collectProps(s, props)
		for field := range props {
			if docsSecretField.MatchString(field) && !docsSecretFields[field] {
				t.Errorf("%s.%s looks like a secret", name, field)
			}
		}
	}
	created := schemas["DocShareLinkCreated"].(map[string]any)["allOf"].([]any)[1].(map[string]any)["properties"].(map[string]any)["url"].(map[string]any)
	if created["readOnly"] != true {
		t.Error("DocShareLinkCreated.url carries the token and must be readOnly (shown once)")
	}
	ticket := schemas["DocCollabTicket"].(map[string]any)["properties"].(map[string]any)["ticket"].(map[string]any)
	if ticket["readOnly"] != true || ticket["maxLength"] == nil {
		t.Error("DocCollabTicket.ticket must be readOnly and bounded")
	}
}

func TestDocsRedefinesNoSharedComponent(t *testing.T) {
	doc := load(t, "docs.yaml")
	comps, _ := doc["components"].(map[string]any)
	schemas, _ := comps["schemas"].(map[string]any)
	for _, name := range []string{"Problem", "PageInfo", "RichText", "MergePreview", "Comment", "Template", "Permissions"} {
		if _, bad := schemas[name]; bad {
			t.Errorf("schema %s is shared or owned by another fragment: use the common.yaml reference or a prefix", name)
		}
	}
	for _, name := range []string{"DocRichText", "DocMergePreview", "DocComment", "DocTemplate"} {
		if _, ok := schemas[name]; !ok {
			t.Errorf("%s missing", name)
		}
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

func TestDocsUrlFieldsRequireHTTPSAndRichTextIsBounded(t *testing.T) {
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch x := v.(type) {
		case map[string]any:
			if x["format"] == "uri" && (x["pattern"] != "^https://" || x["maxLength"] == nil) {
				t.Errorf("%s: uri field without the https pattern and a length bound", path)
			}
			for k, c := range x {
				walk(path+"/"+k, c)
			}
		case []any:
			for _, c := range x {
				walk(path, c)
			}
		}
	}
	doc := load(t, "docs.yaml")
	walk("docs.yaml", doc)
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	rt := schemas["DocRichText"].(map[string]any)["properties"].(map[string]any)
	for _, f := range []string{"text", "markdown"} {
		if rt[f].(map[string]any)["maxLength"] == nil {
			t.Errorf("DocRichText.%s has no maxLength", f)
		}
	}
}

// Every string a client can send is bounded: a maxLength, an enum, a const or a format that bounds it.
func TestDocsRequestStringsAreBounded(t *testing.T) {
	doc := load(t, "docs.yaml")
	comps := doc["components"].(map[string]any)
	schemas := comps["schemas"].(map[string]any)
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
		pm := item.(map[string]any)
		for _, m := range httpMethods {
			op, ok := pm[m].(map[string]any)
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
