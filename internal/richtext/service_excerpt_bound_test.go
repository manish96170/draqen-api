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
	})
}
