package richtext

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func kbDoc(blocks ...string) Doc { return Doc{Schema: 1, Doc: json.RawMessage(docOf(blocks...))} }

func hd(l, s string) string {
	return `{"type":"heading","attrs":{"level":` + l + `},"content":[` + txt(s) + `]}`
}

func textOfDoc(t *testing.T, d Doc) string {
	t.Helper()
	s, err := ToText(d)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestExcerptLimits(t *testing.T) {
	d := kbDoc(para(txt("one")), para(txt("two")), para(txt("three")), para(txt("four")))
	cases := []struct {
		name string
		o    ExcerptOptions
		want string
	}{
		{"default 3 blocks", ExcerptOptions{}, "one\ntwo\nthree"},
		{"max 2", ExcerptOptions{MaxBlocks: 2}, "one\ntwo"},
		{"clamped up", ExcerptOptions{MaxBlocks: 500, MaxChars: -1}, "one\ntwo\nthree\nfour"},
		{"chars block boundary", ExcerptOptions{MaxChars: 7}, "one\ntwo\nt\u2026"},
		{"chars off", ExcerptOptions{MaxChars: -1, MaxBlocks: 1}, "one"},
	}
	for _, c := range cases {
		got, err := Excerpt(d, c.o)
		if err != nil {
			t.Fatal(c.name, err)
		}
		if s := textOfDoc(t, got); s != c.want {
			t.Errorf("%s: %q want %q", c.name, s, c.want)
		}
	}
}

func TestExcerptCutsAtRuneAndKeepsMarks(t *testing.T) {
	long := strings.Repeat("é", 400)
	b := `{"type":"text","text":"` + long + `","marks":[{"type":"bold"}]}`
	got, err := Excerpt(kbDoc(para(b)), ExcerptOptions{})
	if err != nil {
		t.Fatal(err)
	}
	s := textOfDoc(t, got)
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) != 301 || !strings.HasSuffix(s, "\u2026") {
		t.Fatalf("%d runes", utf8.RuneCountInString(s))
	}
	h, _ := ToHTML(got, HTMLOptions{Profile: HTMLKBPublic})
	if !strings.HasPrefix(h, "<p><strong>") || !strings.HasSuffix(h, "\u2026</strong></p>") {
		t.Fatal(h[:40])
	}
}

func TestExcerptBoundsFirstList(t *testing.T) {
	list := `{"type":"bulletList","content":[{"type":"listItem","content":[` + para(txt(strings.Repeat("x", 500))) + `]}]}`
	got, err := Excerpt(kbDoc(list, para(txt("after"))), ExcerptOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if s := textOfDoc(t, got); s != strings.Repeat("x", 300)+"\u2026" {
		t.Fatalf("%.30q", s)
	}
	got, _ = Excerpt(kbDoc(para(txt("short")), list), ExcerptOptions{})
	if textOfDoc(t, got) != "short" {
		t.Fatal("list not dropped when it does not fit")
	}
}

func TestExcerptHeadingAnchor(t *testing.T) {
	d := kbDoc(para(txt("pre")), hd("2", "Setup"), para(txt("s1")), hd("3", "Sub"), para(txt("s2")), hd("2", "Next"), para(txt("n1")))
	got, err := Excerpt(d, ExcerptOptions{HeadingAnchor: "setup", MaxBlocks: 10})
	if err != nil {
		t.Fatal(err)
	}
	if s := textOfDoc(t, got); s != "Setup\ns1\nSub\ns2" {
		t.Fatalf("%q", s)
	}
	if _, err := Excerpt(d, ExcerptOptions{HeadingAnchor: "missing"}); err != ErrAnchorNotFound {
		t.Fatal(err)
	}
}

func TestExcerptStripPrivateAndValid(t *testing.T) {
	m := `{"type":"mention","attrs":{"user_id":"` + u1 + `"}}`
	d := kbDoc(para(txt("a"), m, txt("b")), para(m))
	got, err := Excerpt(d, ExcerptOptions{StripPrivate: true})
	if err != nil || strings.Contains(string(got.Doc), "mention") {
		t.Fatalf("%v %s", err, got.Doc)
	}
	if _, err := Normalize(mustJSON(got), Options{Profile: ProfileDocument}); err != nil {
		t.Fatal(err)
	}
	empty, err := Excerpt(Doc{Schema: 1}, ExcerptOptions{})
	if err != nil || len(empty.Doc) != 0 {
		t.Fatal(empty, err)
	}
}

func TestExcerptNoPartialTags(t *testing.T) {
	d := kbDoc(para(`{"type":"text","text":"`+strings.Repeat("<b>&", 200)+`","marks":[{"type":"bold"}]}`), hd("1", strings.Repeat("h", 400)))
	got, err := Excerpt(d, ExcerptOptions{MaxChars: 50})
	if err != nil {
		t.Fatal(err)
	}
	h, err := ToHTML(got, HTMLOptions{Profile: HTMLKBPublic})
	if err != nil {
		t.Fatal(err)
	}
	if err := strictCheck(h); err != nil || !strings.Contains(h, "\u2026</strong></p>") {
		t.Fatalf("%v %.80s", err, h)
	}
}
