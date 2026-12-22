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

func TestNoteRootDocumentMatchesTheServiceRules(t *testing.T) {
	env, _ := customersSchemas(t)["NoteRichTextDoc"].(map[string]any)
	props, _ := env["properties"].(map[string]any)
	doc, _ := props["doc"].(map[string]any)
	if doc["additionalProperties"] != false {
		t.Errorf("doc additionalProperties = %v, the service refuses unknown root keys", doc["additionalProperties"])
	}
	dp, _ := doc["properties"].(map[string]any)
	if len(dp) != 3 || dp["type"] == nil || dp["content"] == nil || dp["attrs"] == nil {
		t.Errorf("doc properties = %v, want exactly type, content and attrs", dp)
	}
	attrs, _ := dp["attrs"].(map[string]any)
	if attrs["maxProperties"] != 0 {
		t.Errorf("root attrs = %v, the service accepts an empty object or null only", attrs)
	}
	if req, _ := doc["required"].([]any); len(req) != 2 {
		t.Errorf("doc required = %v, want type and content", req)
	}
	content, _ := dp["content"].(map[string]any)
	if content["minItems"] != 1 {
		t.Errorf("content minItems = %v, an empty document is refused", content["minItems"])
	}
	desc, _ := env["description"].(string)
	for _, w := range []string{"20,000 nodes", "200,000 bytes", "422", "integer literal 1", "1.0 and 1e0", "necessary, not sufficient", "F05 RULE-2"} {
		if !strings.Contains(desc, w) {
			t.Errorf("description does not state %q", w)
		}
	}
}

func TestCreateNoteRequiresABody(t *testing.T) {
	schemas := customersSchemas(t)
	create, _ := schemas["NoteCreate"].(map[string]any)
	if req, _ := create["required"].([]any); len(req) != 1 || req[0] != "body" {
		t.Errorf("NoteCreate required = %v, want [body]", req)
	}
	if write, _ := schemas["NoteWrite"].(map[string]any); write["required"] != nil {
		t.Errorf("NoteWrite (patch) must keep body optional: %v", write["required"])
	}
	for _, o := range customersOps(t) {
		body, _ := o.op["requestBody"].(map[string]any)
		c, _ := body["content"].(map[string]any)
		js, _ := c["application/json"].(map[string]any)
		sc, _ := js["schema"].(map[string]any)
		want := map[string]string{"createNote": "#/components/schemas/NoteCreate", "updateNote": "#/components/schemas/NoteWrite"}[o.id]
		if want != "" && sc["$ref"] != want {
			t.Errorf("%s request schema = %v, want %s", o.id, sc["$ref"], want)
		}
	}
}
