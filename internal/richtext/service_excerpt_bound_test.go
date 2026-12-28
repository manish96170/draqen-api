package richtext

import (
	"strings"
	"testing"
)

func TestExcerptBoundsHugeFirstBlock(t *testing.T) {
	br := `{"type":"hardBreak"}`
	item := `{"type":"listItem","content":[` + para(txt("item")) + `]}`
	cell := `{"type":"tableCell","content":[` + para(txt("cell")) + `]}`
	row := `{"type":"tableRow","content":[` + strings.Repeat(cell+",", 19) + cell + `]}`
	cases := map[string]string{
		"hardbreak paragraph": para(txt(strings.Repeat("a", 100000)), br, txt(strings.Repeat("b", 100000))),
		"many breaks":         para(strings.Repeat(br+",", 5000) + br),
		"code block":          `{"type":"codeBlock","content":[` + txt(strings.Repeat("c", 100000)) + `]}`,
		"list":                `{"type":"bulletList","content":[` + strings.Repeat(item+",", 3000) + item + `]}`,
		"table":               `{"type":"table","content":[` + strings.Repeat(row+",", 49) + row + `]}`,
	}
	for name, blk := range cases {
		got, err := Excerpt(kbDoc(blk), ExcerptOptions{})
		if err != nil {
			t.Fatal(name, err)
		}
		if n := len(got.Doc); n == 0 || n > 10000 {
			t.Errorf("%s: excerpt is %d bytes", name, n)
		}
		if h, err := ToHTML(got, HTMLOptions{Profile: HTMLKBPublic}); err != nil || strictCheck(h) != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func FuzzExcerpt(f *testing.F) {
	f.Add(docOf(para(txt("hello world"), `{"type":"hardBreak"}`, txt("more"))), 5, 2)
	f.Add(docOf(hd("1", "T"), para(txt("x"))), 1, 1)
	f.Fuzz(func(t *testing.T, doc string, chars, blocks int) {
		got, err := Excerpt(Doc{Schema: 1, Doc: []byte(doc)}, ExcerptOptions{MaxChars: chars % 400, MaxBlocks: blocks % 60})
		if err != nil {
			return
		}
		if _, err := Normalize(mustJSON(got), Options{Profile: ProfileDocument}); err != nil {
			t.Fatalf("invalid excerpt: %v", err)
		}
		lim := chars % 400
		if lim == 0 {
			lim = 300
		}
		if txt, err := ToText(got); lim > 0 && err == nil && len([]rune(txt)) > lim+1 {
			t.Fatalf("%d runes for MaxChars %d", len([]rune(txt)), lim)
		}
	})
}

func excerptRunes(t *testing.T, d Doc, max int) {
	t.Helper()
	ex, err := Excerpt(d, ExcerptOptions{MaxChars: max, MaxBlocks: 50})
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(textOfDoc(t, ex))); n > max+1 {
		t.Fatalf("ToText(Excerpt) has %d runes, max %d", n, max+1)
	}
}

func TestExcerptCountsLeafTextAndSeparators(t *testing.T) {
	emoji := `{"type":"emoji","attrs":{"shortcode":"smile"}}`
	img := `{"type":"image","attrs":{"file_id":"` + u1 + `","alt":"` + strings.Repeat("a", 3) + `"}}`
	item := `{"type":"listItem","content":[` + para(txt("item")) + `]}`
	cell := `{"type":"tableCell","content":[` + para(txt("c")) + `]}`
	row := `{"type":"tableRow","content":[` + strings.Repeat(cell+",", 19) + cell + `]}`
	docs := map[string]Doc{
		"emoji":  kbDoc(para(strings.Repeat(emoji+",", 499) + emoji)),
		"images": kbDoc(para(strings.Repeat(img+",", 399) + img)),
		"list":   kbDoc(`{"type":"bulletList","content":[` + strings.Repeat(item+",", 100) + item + `]}`),
		"table":  kbDoc(`{"type":"table","content":[` + strings.Repeat(row+",", 9) + row + `]}`),
		"blocks": kbDoc(strings.Repeat(para(txt("ab"))+",", 40) + para(txt("ab"))),
	}
	for name, d := range docs {
		for _, max := range []int{1, 2, 7, 50, 300} {
			t.Run(name, func(t *testing.T) { excerptRunes(t, d, max) })
		}
	}
}
