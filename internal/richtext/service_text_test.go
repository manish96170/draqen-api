package richtext

import (
	"strings"
	"testing"
)

func TestToTextMatchesDerived(t *testing.T) {
	files := []string{"01_marks", "03_headings_slugs", "04_nested_lists", "08_table_spans", "10_hardbreak_rtl", "15_emoji", "11_mention_public", "16_image_allowed_and_denied", "39_unicode_zero_width_nul_2028"}
	for _, f := range files {
		in := readKB(t, f)
		var d Doc
		if err := jsonUnmarshal(in, &d); err != nil {
			t.Fatal(err)
		}
		n, err := Normalize(in, Options{Profile: ProfileDocument})
		if err != nil {
			t.Fatal(f, err)
		}
		got, err := ToText(n.Canonical)
		if err != nil || got != n.Text {
			t.Errorf("%s: %q vs %q (%v)", f, got, n.Text, err)
		}
	}
	if s, err := ToText(Doc{Schema: 1}); s != "" || err != nil {
		t.Fatal(s, err)
	}
	if _, err := ToText(Doc{Schema: 2}); err == nil {
		t.Fatal("schema 2 accepted")
	}
}

func TestSlugs(t *testing.T) {
	cases := map[string]string{"Hello, World!": "hello-world", "  --  ": "section", "ÄÖ Ü": "äö-ü", "ﬁne": "fine", "a": "a", strings.Repeat("x", 100): strings.Repeat("x", 64)}
	for in, want := range cases {
		if got := slugBase(in); got != want {
			t.Errorf("%q: %q want %q", in, got, want)
		}
	}
	d := kbDoc(hd("1", "A"), hd("2", "A"), hd("2", "A-2"), hd("2", "A"))
	an, err := HeadingAnchors(d)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, a := range an {
		if seen[a.ID] {
			t.Fatalf("duplicate id %s", a.ID)
		}
		seen[a.ID] = true
	}
	if an[0].ID != "a" || an[1].ID != "a-2" || an[3].ID == "a-2" {
		t.Fatalf("%+v", an)
	}
	h, _ := ToHTML(d, HTMLOptions{Profile: HTMLKBPublic})
	for _, a := range an {
		if !strings.Contains(h, `id="`+a.ID+`"`) {
			t.Fatalf("ToHTML ids differ from HeadingAnchors: %s", h)
		}
	}
}
