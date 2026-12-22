package contract

import (
	"strings"
	"testing"
)

func TestProjectLinkOperationsDocumentTheirErrors(t *testing.T) {
	want := map[string][]string{
		"linkCustomerProject":   {"project_link_limit", "customers.error.project_link_limit", "500", "409"},
		"unlinkCustomerProject": {"not linked", "identical 404", "project.read"},
	}
	found := 0
	for _, o := range customersOps(t) {
		words, ok := want[o.id]
		if !ok {
			continue
		}
		found++
		desc, _ := o.op["description"].(string)
		for _, w := range words {
			if !strings.Contains(desc, w) {
				t.Errorf("%s: description does not mention %q", o.id, w)
			}
		}
	}
	if found != len(want) {
		t.Errorf("found %d of %d operations", found, len(want))
	}
}

func TestNoteBodiesAreEnvelopeTyped(t *testing.T) {
	schemas := customersSchemas(t)
	for _, c := range []struct{ name, text string }{{"NoteBody", "text"}, {"NoteWriteBody", ""}} {
		props, _ := schemas[c.name].(map[string]any)["properties"].(map[string]any)
		j, _ := props["json"].(map[string]any)
		if j["$ref"] != "#/components/schemas/NoteRichTextDoc" {
			t.Errorf("%s.json = %v", c.name, j)
		}
		if _, has := props["text"]; has != (c.text != "") {
			t.Errorf("%s text presence = %v", c.name, has)
		}
	}
	for name, field := range map[string]string{"Note": "body", "NoteWrite": "body"} {
		props, _ := schemas[name].(map[string]any)["properties"].(map[string]any)
		b, _ := props[field].(map[string]any)
		if ref, _ := b["$ref"].(string); !strings.HasPrefix(ref, "#/components/schemas/Note") {
			t.Errorf("%s.body = %v", name, b)
		}
	}
}

func TestNoteRichTextDocIsAStrictEnvelope(t *testing.T) {
	d, _ := customersSchemas(t)["NoteRichTextDoc"].(map[string]any)
	if d == nil {
		t.Fatal("NoteRichTextDoc is not defined")
	}
	if d["additionalProperties"] != false {
		t.Errorf("envelope additionalProperties = %v, the service refuses extra keys", d["additionalProperties"])
	}
	props, _ := d["properties"].(map[string]any)
	if len(props) != 2 || props["schema"] == nil || props["doc"] == nil {
		t.Errorf("envelope properties = %v, want schema and doc", props)
	}
	if req, _ := d["required"].([]any); len(req) != 2 {
		t.Errorf("required = %v", req)
	}
	doc, _ := props["doc"].(map[string]any)
	if doc["type"] != "object" || doc["required"] == nil {
		t.Errorf("doc = %v", doc)
	}
}
