package segment

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
)

// gen builds random canonical documents (adjacent text nodes never share their marks) and records canary strings that
// must never reach a provider.
type gen struct {
	r       *rand.Rand
	n       int
	canary  []string
	opt     Options
	unknown []string
}

type obj = map[string]any

var words = []string{"hello", "world", "Backlog", "ملف المشروع", "שלום עולם", "日本語のテキスト", "한국어 텍스트", "ñandú", "ß ﬁ İ", "a&b", "x<y>z",
	"&amp;", "&lt;r id=\"r1\">", "<x id=\"p1\"/>", "\u27e6p1\u27e7", "\u27e6 /r2 \u27e7", "a \u27e7 b", "😀 emoji", "e\u0301", "I'm", "(see)", "10:30:45", "C#"}

func newGen(seed int64) *gen {
	return &gen{r: rand.New(rand.NewSource(seed)), opt: Options{TeamKeys: map[string]struct{}{"DQ": {}}}}
}

func (g *gen) pick(a []string) string { return a[g.r.Intn(len(a))] }

func (g *gen) text() string {
	var parts []string
	for i := 0; i <= g.r.Intn(4); i++ {
		parts = append(parts, g.pick(words))
		if g.r.Intn(4) == 0 {
			g.n++
			c := fmt.Sprintf("https://canary%d.example/p?q=%d", g.n, g.n)
			switch g.r.Intn(6) {
			case 1:
				c = fmt.Sprintf("canary%d@mail.example", g.n)
			case 2:
				c = fmt.Sprintf("DQ-%d", 100+g.n)
			case 3:
				c = fmt.Sprintf("@canary%d", g.n)
			case 4:
				c = fmt.Sprintf(":canary%d:", g.n)
			case 5:
				g.unknown = append(g.unknown, fmt.Sprintf("ZZZ-%d", g.n))
				c = ""
				parts = append(parts, g.unknown[len(g.unknown)-1])
			}
			if c != "" {
				g.canary = append(g.canary, c)
				parts = append(parts, c)
			}
		}
	}
	return strings.Join(parts, " ")
}

func (g *gen) marks() []any {
	pool := []obj{{"type": "bold"}, {"type": "italic"}, {"type": "strike"},
		{"type": "link", "attrs": obj{"href": "https://l.example/a?b=1&c=2", "title": "t"}}, {"type": "commentAnchor", "attrs": obj{"id": "c1"}}}
	var out []any
	for _, m := range pool {
		if g.r.Intn(4) == 0 {
			out = append(out, m)
		}
	}
	return out
}

func (g *gen) inline() []any {
	var out []any
	var last []any
	lastText := false
	for i := 0; i <= g.r.Intn(6); i++ {
		switch k := g.r.Intn(8); {
		case k < 4:
			m := g.marks()
			if lastText && (len(m) == len(last) && (len(m) == 0 || reflect.DeepEqual(m, last))) {
				continue
			}
			n := obj{"type": "text", "text": g.text()}
			if len(m) > 0 {
				n["marks"] = m
			}
			out, last, lastText = append(out, n), m, true
		case k == 4:
			g.n++
			c := fmt.Sprintf("CODE%d", g.n)
			g.canary = append(g.canary, c)
			out, lastText = append(out, obj{"type": "text", "text": c, "marks": []any{obj{"type": "code"}}}), false
		default:
			out, lastText = append(out, g.atom()), false
		}
	}
	return out
}

func (g *gen) atom() obj {
	g.n++
	switch g.r.Intn(4) {
	case 0:
		return obj{"type": "mention", "attrs": obj{"user_id": fmt.Sprintf("u%d", g.n), "label": fmt.Sprintf("MEN%d", g.n)}}
	case 1:
		return obj{"type": "issueLink", "attrs": obj{"issue_id": fmt.Sprintf("i%d", g.n), "label": fmt.Sprintf("ISS%d", g.n)}}
	case 2:
		return obj{"type": "emoji", "attrs": obj{"shortcode": "tada"}}
	}
	return obj{"type": "hardBreak"}
}
