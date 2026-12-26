package contract

import (
	"strings"
	"testing"
)

func customersSchemas(t *testing.T) map[string]any {
	t.Helper()
	comps, _ := load(t, customersFile)["components"].(map[string]any)
	schemas, _ := comps["schemas"].(map[string]any)
	if len(schemas) != 57 {
		t.Fatalf("schemas = %d, want 57 (the 53 of section 4.3 less Problem, PageInfo and JobRef, plus RequestWriteResult, RequestWriteEnvelope, HealthConfigWriteResult, NoteBody, NoteWriteBody, NoteCreate and NoteRichTextDoc)", len(schemas))
	}
	return schemas
}

// F14 mints no secret: the TXT value of the domain check is a public DNS record.
func TestCustomersSchemasNeverExposeSecrets(t *testing.T) {
	for name, s := range customersSchemas(t) {
		var names []string
		collectNames(s, &names)
		for _, n := range names {
			if secretName.MatchString(n) {
				t.Errorf("%s exposes %q", name, n)
			}
		}
	}
}

func TestCustomersSharedComponentsAreNotRedefined(t *testing.T) {
	schemas := customersSchemas(t)
	for _, n := range []string{"Problem", "PageInfo", "JobRef", "MergeRequest"} {
		if schemas[n] != nil {
			t.Errorf("schema %s was pasted under its own name", n)
		}
	}
	if schemas["CustomerMergeRequest"] == nil {
		t.Error("CustomerMergeRequest missing")
	}
	comps := load(t, customersFile)["components"].(map[string]any)
	if comps["responses"] != nil || comps["securitySchemes"] != nil {
		t.Error("local responses or security schemes: common.yaml and _base.yaml own them")
	}
	params, _ := comps["parameters"].(map[string]any)
	for _, n := range []string{"First", "After", "Count", "IdempotencyKey", "CustomerId"} {
		if params[n] != nil {
			t.Errorf("parameter %s is shared or owned by another fragment", n)
		}
	}
}

func TestCustomersUrlFieldsRequireHTTPSAndRequestStringsAreBounded(t *testing.T) {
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
	walk(customersFile, load(t, customersFile))
	schemas := customersSchemas(t)
	for _, name := range []string{"CustomerCreate", "CustomerPatch", "ContactCreate", "RequestCreate", "TierWrite", "DomainCreate"} {
		props := schemas[name].(map[string]any)["properties"].(map[string]any)
		for f, p := range props {
			m, _ := p.(map[string]any)
			if m["type"] == "string" && m["format"] == nil && m["enum"] == nil && m["maxLength"] == nil && m["pattern"] == nil {
				t.Errorf("%s.%s: unbounded string in a request body", name, f)
			}
		}
	}
}

func TestCustomersReusesTheSharedRefs(t *testing.T) {
	raw := load(t, customersFile)
	text := customersRefs(raw)
	for _, want := range []string{
		"identity.yaml#/components/schemas/JobRef", "issues.yaml#/components/schemas/RichText", "issues.yaml#/components/schemas/Issue",
		"common.yaml#/components/schemas/PageInfo", "common.yaml#/components/schemas/Problem",
	} {
		if !strings.Contains(text, want+"\n") {
			t.Errorf("no reference to %s", want)
		}
	}
}

func customersRefs(v any) string {
	var b strings.Builder
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if r, ok := x["$ref"].(string); ok {
				b.WriteString(r + "\n")
			}
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	walk(v)
	return b.String()
}
