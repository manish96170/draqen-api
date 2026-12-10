package contract

import (
	"regexp"
	"testing"
)

var kbSecretField = regexp.MustCompile(`(?i)secret|token|password|private_key|key_hash`)

// F13 carries no secret: the DNS records of the domain check are public values.
func TestKbSchemasNeverExposeSecrets(t *testing.T) {
	for _, f := range []string{"kb.yaml", "kb-public.yaml"} {
		comps, _ := load(t, f)["components"].(map[string]any)
		schemas, _ := comps["schemas"].(map[string]any)
		if len(schemas) == 0 {
			t.Fatalf("%s: no schemas", f)
		}
		for name, s := range schemas {
			props := map[string]any{}
			collectProps(s, props)
			for field := range props {
				if kbSecretField.MatchString(field) {
					t.Errorf("%s: %s.%s looks like a secret", f, name, field)
				}
			}
		}
	}
}

func TestKbUrlFieldsRequireHTTPSAndRichTextIsBounded(t *testing.T) {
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
	for _, f := range []string{"kb.yaml", "kb-public.yaml"} {
		walk(f, load(t, f))
	}
	schemas := load(t, "kb.yaml")["components"].(map[string]any)["schemas"].(map[string]any)
	rt := schemas["KbRichText"].(map[string]any)["properties"].(map[string]any)
	for _, f := range []string{"text", "markdown"} {
		if rt[f].(map[string]any)["maxLength"] == nil {
			t.Errorf("KbRichText.%s has no maxLength", f)
		}
	}
}
