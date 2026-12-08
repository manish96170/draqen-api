package segment

import (
	"strings"
	"testing"
)

func nested(depth int) string {
	return strings.Repeat(`{"type":"blockquote","content":[`, depth) + `{"type":"paragraph","content":[{"type":"text","text":"x"}]}` +
		strings.Repeat(`]}`, depth)
}

func TestDocLimits(t *testing.T) {
	para := `{"type":"paragraph","content":[{"type":"text","text":"a"}]}`
	wrap := func(s string) string { return `{"type":"doc","content":[` + s + `]}` }
	cases := []struct{ name, doc, code string }{
		{"too big", `{"type":"doc","x":"` + strings.Repeat("a", MaxDocBytes) + `"}`, CodeTooLarge},
		{"too many nodes", wrap(strings.Repeat(para+",", MaxNodes/2) + para), CodeTooLarge},
		{"depth", nested(MaxDepth + 1), CodeTooDeep},
		{"depth bomb", nested(50000), CodeBadDoc},
		{"huge text", wrap(`{"type":"paragraph","content":[{"type":"text","text":"` + strings.Repeat("a", MaxScanBytes+1) + `"}]}`), CodeTooLarge},
		{"token bomb", wrap(`{"type":"paragraph","content":[{"type":"text","text":"` + strings.Repeat("@a ", MaxScanTokens+1) + `"}]}`), CodeTooLarge},
		{"not json", `{"type":`, CodeBadDoc},
		{"array", `[]`, CodeBadDoc},
		{"null", `null`, CodeBadDoc},
		{"trailing", `{"type":"doc"} {}`, CodeBadDoc},
	}
	for _, c := range cases {
		_, err := Extract([]byte(c.doc), Options{})
		if got := code(err); got != c.code {
			t.Errorf("%s: code %q (%v), want %q", c.name, got, err, c.code)
		}
	}
}

func TestDocLimitBoundaries(t *testing.T) {
	if _, err := Extract([]byte(nested(MaxDepth)), Options{}); err != nil {
		t.Fatalf("depth just inside the limit: %v", err)
	}
	para := `{"type":"paragraph","content":[{"type":"text","text":"a"}]}`
	atLimit := `{"type":"doc","content":[` + strings.Repeat(para+",", MaxNodes/2-2) + para + `]}`
	if _, err := Extract([]byte(atLimit), Options{}); err != nil {
		t.Fatalf("node count just inside the limit: %v", err)
	}
	if _, err := Extract([]byte(`{"type":"doc","content":[]}`), Options{}); err != nil {
		t.Fatal(err)
	}
}

func TestOversizedDocIsRejectedBeforeParsing(t *testing.T) {
	doc := []byte(strings.Repeat(" ", MaxDocBytes+1))
	if d := allocOf(func() { _, _ = Extract(doc, Options{}) }); d > 1<<16 {
		t.Fatalf("allocated %d bytes for a rejected document", d)
	}
}
