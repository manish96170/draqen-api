package richtext

import (
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"testing"
)

func checkRoundTrip(t *testing.T, name string, d Doc) {
	t.Helper()
	root, err := loadDoc(d)
	if err != nil || root == nil {
		return
	}
	md, err := ToMarkdown(d)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if want, got := docSig(root), parseSig(md); want != got {
		t.Fatalf("%s: round trip differs\nmarkdown: %q\nwant: %s\ngot:  %s\ndoc: %s", name, md, want, got, d.Doc)
	}
}

// The three reproducers of the review (a text node with blank lines, a ":---" line, bare URLs) plus a fixed-seed random corpus.
func TestMarkdownRoundTrip(t *testing.T) {
	for name, text := range map[string]string{
		"blank line":   "a\n\nb",
		"spaces line":  "a\n  \nb",
		"table delim":  "x\n:---",
		"table delim2": "-\n:-",
		"autolinks":    "http://a.b www.a.b a@b.co https://c.d mailto:x@y.zz",
		"trailing sp":  "a  \nb",
	} {
		checkRoundTrip(t, name, Doc{Schema: 1, Doc: []byte(docOf(para(txt(text))))})
	}
	n, _ := strconv.Atoi(os.Getenv("ROUNDTRIP_SEEDS")) // a deeper local run: ROUNDTRIP_SEEDS=100000
	for seed := int64(0); seed < int64(max(n, 3000)); seed++ {
		checkRoundTrip(t, fmt.Sprint("seed ", seed), randDoc(rand.New(rand.NewSource(seed)), false))
	}
}
