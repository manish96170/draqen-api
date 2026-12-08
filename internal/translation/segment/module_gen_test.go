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

// canaryFor returns text that must be protected whole; every one carries the marker Q<n>Q in its tail (and the e-mail
// addresses in the domain too), so a partial protection leaks the marker and the test sees it.
func (g *gen) canaryFor(kind int) string {
	n := g.n
	q := fmt.Sprintf("Q%dQ", n)
	switch kind {
	case 1:
		return fmt.Sprintf("canary%d@mail.example", n)
	case 2:
		return fmt.Sprintf("DQ-%d", 100+n)
	case 3:
		return "@canary" + q
	case 4:
		return fmt.Sprintf(":canary%d:", n)
	case 6:
		return fmt.Sprintf("https://%s.example/путь/%s", q, q)
	case 7:
		return fmt.Sprintf("https://例え%s.jp/日本語/ページ/%s", q, q)
	case 8:
		return fmt.Sprintf("https://%s.example/مسار/ملف/%s", q, q)
	case 9:
		return fmt.Sprintf("https://münchen%s.de/straße/%s", q, q)
	case 10:
		return fmt.Sprintf("https://%s.example/🎉/%s?a=1&b=é", q, q)
	case 11:
		return fmt.Sprintf("jürgen%s@exämple%s.com", q, q)
	case 12:
		return "@José_" + q
	case 13:
		return "#café_" + q
	case 14:
		return "@иван" + q + ".ok"
	}
	return fmt.Sprintf("https://canary%s.example/p?q=%d", q, n)
}

func (g *gen) text() string {
	var parts []string
	for i := 0; i <= g.r.Intn(4); i++ {
		parts = append(parts, g.pick(words))
		if g.r.Intn(3) == 0 {
			g.n++
			if k := g.r.Intn(16); k == 5 {
				g.unknown = append(g.unknown, fmt.Sprintf("ZZZ-%d", g.n))
				parts = append(parts, g.unknown[len(g.unknown)-1])
			} else {
				c := g.canaryFor(k)
				g.canary = append(g.canary, fmt.Sprintf("Q%dQ", g.n))
				if k == 1 || k == 2 || k == 4 {
					g.canary[len(g.canary)-1] = c
				}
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
