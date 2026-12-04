package richtext

import (
	"encoding/json"
	"regexp"
	"testing"
)

const helloCanonical = `{"content":[{"content":[{"text":"hello","type":"text"}],"type":"paragraph"}],"type":"doc"}`

// Independent vector over the stored envelope: printf '%s' '{"doc":<helloCanonical>,"schema":1}' | shasum -a 256 | cut -c1-32
const helloEtag = "17870e13c5d89916560ce7e951b36ae4"

func TestEtagVector(t *testing.T) {
	if got := Etag(Doc{Schema: 1, Doc: json.RawMessage(helloCanonical)}); got != helloEtag {
		t.Fatalf("etag = %s, want %s", got, helloEtag)
	}
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(helloEtag) {
		t.Fatal("etag shape")
	}
}

func TestEtagIsStableAcrossKeyOrderAndWhitespace(t *testing.T) {
	variants := []string{
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hello"}]}]}`,
		"{ \"type\" : \"doc\",\n \"content\":[{\"content\":[{\"text\":\"hello\",\"type\":\"text\"}],\"type\":\"paragraph\"}] }",
	}
	for _, v := range variants {
		if got := Etag(Doc{Schema: 1, Doc: json.RawMessage(v)}); got != helloEtag {
			t.Errorf("etag(%s) = %s", v, got)
		}
		d, err := run(t, ProfileDocument, env(v))
		if err != nil || string(d.Canonical.Doc) != helloCanonical || Etag(d.Canonical) != helloEtag {
			t.Errorf("normalise %s: %s %v", v, d.Canonical.Doc, err)
		}
	}
	other := Etag(Doc{Schema: 1, Doc: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hellO"}]}]}`)})
	if other == helloEtag {
		t.Fatal("different content, same etag")
	}
}

func TestEtagOfEmptyIsEmpty(t *testing.T) {
	for _, d := range []Doc{{}, {Schema: 1}, {Schema: 1, Doc: json.RawMessage("null")}, {Schema: 1, Doc: json.RawMessage(" null ")}} {
		if got := Etag(d); got != "" {
			t.Errorf("etag(%+v) = %q", d, got)
		}
	}
	d, err := run(t, ProfileDocument, env(docOf(para())))
	if err != nil || Etag(d.Canonical) != "" {
		t.Fatalf("empty doc etag %q, %v", Etag(d.Canonical), err)
	}
}

func TestEtagOfUnparseableDocDoesNotPanic(t *testing.T) {
	a := Etag(Doc{Schema: 1, Doc: json.RawMessage(`{"a":`)})
	b := Etag(Doc{Schema: 1, Doc: json.RawMessage(`{"a":1,"a":2}`)})
	if a == "" || b == "" || a == b {
		t.Fatalf("unparseable docs: %q %q", a, b)
	}
}

func TestNormaliseTwiceIsTheSameBytes(t *testing.T) {
	for _, f := range loadFixtures(t) {
		if f.WantCode != "" {
			continue
		}
		p := profileOf(f.Profile)
		first, err := run(t, p, f.bytes())
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		again, _ := json.Marshal(first.Canonical)
		second, err := run(t, p, again)
		if err != nil {
			t.Fatalf("%s: second pass: %v", f.Name, err)
		}
		if string(first.Canonical.Doc) != string(second.Canonical.Doc) || first.Text != second.Text {
			t.Errorf("%s not idempotent:\n%s\n%s", f.Name, first.Canonical.Doc, second.Canonical.Doc)
		}
	}
}

func TestCanonicalOutputDoesNotDependOnInputKeyOrder(t *testing.T) {
	a := `{"schema":1,"doc":{"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","marks":[{"type":"bold"}],"text":"x"}]}]}}`
	b := `{"doc":{"content":[{"content":[{"text":"x","marks":[{"type":"bold"}],"type":"text"}],"attrs":{"level":2},"type":"heading"}],"type":"doc"},"schema":1}`
	da, _ := run(t, ProfileDocument, []byte(a))
	db, _ := run(t, ProfileDocument, []byte(b))
	if string(da.Canonical.Doc) != string(db.Canonical.Doc) || da.Canonical.Doc == nil {
		t.Fatalf("%s != %s", da.Canonical.Doc, db.Canonical.Doc)
	}
}
