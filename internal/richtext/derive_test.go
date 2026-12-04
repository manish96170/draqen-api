package richtext

import (
	"strings"
	"testing"
)

func TestPreviewIsFiveHundredCharacters(t *testing.T) {
	long := strings.Repeat("é", 700)
	d, err := run(t, ProfileDocument, env(docOf(para(txt(long)))))
	if err != nil {
		t.Fatal(err)
	}
	if got := []rune(d.Preview); len(got) != 500 || string(got) != strings.Repeat("é", 500) {
		t.Fatalf("preview has %d runes", len(got))
	}
	if len([]rune(d.Text)) != 700 {
		t.Fatalf("text truncated to %d runes", len([]rune(d.Text)))
	}
	exact := strings.Repeat("a", 500)
	d, _ = run(t, ProfileDocument, env(docOf(para(txt(exact)))))
	if d.Preview != exact {
		t.Fatalf("500 characters were cut: %d", len(d.Preview))
	}
}

func TestPreviewCollapsesWhitespace(t *testing.T) {
	d, err := run(t, ProfileDocument, env(docOf(para(txt("a  \t b"), `{"type":"hardBreak"}`, txt("c")), para(txt("d")))))
	if err != nil {
		t.Fatal(err)
	}
	if d.Text != "a  \t b\nc\nd" || d.Preview != "a b c d" {
		t.Fatalf("text %q preview %q", d.Text, d.Preview)
	}
}

func TestIDsAreUniqueAndInDocumentOrder(t *testing.T) {
	m := func(id string) string { return `{"type":"mention","attrs":{"user_id":"` + id + `"}}` }
	d, err := run(t, ProfileDocument, env(docOf(para(m(u2), m(u1), m(u2), m(strings.ToUpper(u2))))))
	if err != nil {
		t.Fatal(err)
	}
	ids(t, d.MentionUserIDs, []string{u2, u1})
}

func TestTextOfInlineNodes(t *testing.T) {
	in := docOf(para(`{"type":"mention","attrs":{"user_id":"`+u1+`"}}`, txt("|"), `{"type":"emoji","attrs":{"shortcode":"+1"}}`), `{"type":"horizontalRule"}`, para(txt("z")))
	d, err := run(t, ProfileDocument, env(in))
	if err != nil || d.Text != "|:+1:\n\nz" {
		t.Fatalf("text %q, %v", d.Text, err)
	}
}
