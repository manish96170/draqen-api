package customers

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

const noteDoc = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hello"}]}]}`

func TestNormalizeNoteAcceptsOnlyTheEnvelope(t *testing.T) {
	ok, err := normalizeNote(&RichText{JSON: json.RawMessage(`{"schema":1,"doc":` + noteDoc + `}`)})
	if err != nil || ok.text != "hello" {
		t.Fatalf("envelope refused: %v %+v", err, ok)
	}
	bad := map[string]string{
		"bare root":      noteDoc,
		"schema 2":       `{"schema":2,"doc":` + noteDoc + `}`,
		"schema float":   `{"schema":1.0,"doc":` + noteDoc + `}`,
		"schema exp":     `{"schema":1e0,"doc":` + noteDoc + `}`,
		"schema string":  `{"schema":"1","doc":` + noteDoc + `}`,
		"no schema":      `{"doc":` + noteDoc + `}`,
		"no doc":         `{"schema":1}`,
		"doc null":       `{"schema":1,"doc":null}`,
		"doc array":      `{"schema":1,"doc":[]}`,
		"extra key":      `{"schema":1,"doc":` + noteDoc + `,"x":1}`,
		"trailing value": `{"schema":1,"doc":` + noteDoc + `} {}`,
		"array":          `[]`,
	}
	for name, raw := range bad {
		_, err := normalizeNote(&RichText{JSON: json.RawMessage(raw)})
		if err == nil || err.Error() == "" {
			t.Errorf("%s accepted", name)
		}
	}
	for _, b := range []*RichText{nil, {}, {JSON: json.RawMessage(`null`)}} {
		if _, err := normalizeNote(b); err == nil {
			t.Errorf("empty body %+v accepted", b)
		}
	}
}

func TestNoteSerializesExactlyTheContractKeys(t *testing.T) {
	n := noteView(NoteRow{BodyJSON: json.RawMessage(noteDoc), BodyText: "hello"})
	if got, want := jsonKeys(t, n), []string{"author_id", "body", "created_at", "customer_id", "edited_at", "id", "is_pinned"}; !slices.Equal(got, want) {
		t.Errorf("note keys %v, want %v", got, want)
	}
	if got, want := jsonKeys(t, n.Body), []string{"json", "text"}; !slices.Equal(got, want) {
		t.Errorf("body keys %v, want %v", got, want)
	}
	var env map[string]json.RawMessage
	if err := json.Unmarshal(n.Body.JSON, &env); err != nil || string(env["schema"]) != "1" || string(env["doc"]) != noteDoc {
		t.Errorf("body.json is not the envelope: %s", n.Body.JSON)
	}
}

func TestNormalizeNoteRootAttrsAreEmptyOrNull(t *testing.T) {
	para := `"content":[{"type":"paragraph","content":[{"type":"text","text":"hello"}]}]`
	for name, attrs := range map[string]string{"empty object": `{}`, "null": `null`} {
		n, err := normalizeNote(&RichText{JSON: json.RawMessage(`{"schema":1,"doc":{"type":"doc","attrs":` + attrs + `,` + para + `}}`)})
		if err != nil || n.text != "hello" || strings.Contains(string(n.json), "attrs") {
			t.Errorf("root attrs %s: %v %s", name, err, n.json)
		}
	}
	for name, attrs := range map[string]string{"key": `{"level":1}`, "string": `"x"`, "array": `[]`} {
		if _, err := normalizeNote(&RichText{JSON: json.RawMessage(`{"schema":1,"doc":{"type":"doc","attrs":` + attrs + `,` + para + `}}`)}); err == nil {
			t.Errorf("root attrs %s accepted", name)
		}
	}
}
