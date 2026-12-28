package richtext

import (
	"encoding/json"
	"math/rand"
	"regexp"
	"strings"
	"testing"
)

var badOut = regexp.MustCompile(`(?i)<script|<iframe|\son\w+\s*=|javascript:|vbscript:|data:`)

func kbHostile() []string {
	return []string{"<script>x</script>", `" onerror="x`, "javascript:alert(1)", "&#106;avascript:x", "data:text/html,x", "\u202e", "a\tb",
		"//evil.example", "https://e.org/?a=1&b=2", "mailto:a@b.example", " java\nscript:x", "<img src=x onerror=y>", "&lt;b&gt;", "x"}
}

func randKBDoc(r *rand.Rand) Doc {
	h := kbHostile()
	pick := func() string { b, _ := json.Marshal(h[r.Intn(len(h))]); return string(b) }
	var blocks []string
	for i := 0; i < 1+r.Intn(5); i++ {
		switch r.Intn(5) {
		case 0:
			blocks = append(blocks, `{"type":"heading","attrs":{"level":`+string(rune('1'+r.Intn(3)))+`},"content":[{"type":"text","text":`+pick()+`}]}`)
		case 1:
			blocks = append(blocks, `{"type":"paragraph","content":[{"type":"text","text":"l","marks":[{"type":"link","attrs":{"href":`+pick()+`}},{"type":"bold"}]}]}`)
		case 2:
			blocks = append(blocks, `{"type":"image","attrs":{"file_id":"`+u1+`","alt":`+pick()+`}}`)
		case 3:
			blocks = append(blocks, `{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":`+pick()+`}]}]}]}`)
		default:
			blocks = append(blocks, `{"type":"paragraph","content":[{"type":"text","text":`+pick()+`}]}`)
		}
	}
	return Doc{Schema: 1, Doc: json.RawMessage(docOf(blocks...))}
}

func TestToHTMLProperties(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for i := 0; i < 600; i++ {
		d := randKBDoc(r)
		for _, p := range []HTMLProfile{HTMLKBPublic, HTMLKBCustomer, HTMLKBInternal} {
			o := HTMLOptions{Profile: p, FileURL: kbFileURL}
			a, err := ToHTML(d, o)
			if err != nil {
				continue
			}
			if err := strictCheck(a); err != nil {
				t.Fatalf("%v\n%s\n%s", err, d.Doc, a)
			}
			if b, _ := ToHTML(d, o); a != b {
				t.Fatal("not deterministic")
			}
			if badOut.MatchString(stripEscaped(a)) {
				t.Fatalf("dangerous output:\n%s", a)
			}
		}
	}
}

// stripEscaped keeps only the tags with their attribute values emptied: text and quoted values are escaped data, markup is
// what the dangerous patterns are searched in (href and src schemes are checked by strictCheck).
func stripEscaped(html string) string {
	tags := strings.Join(regexp.MustCompile(`<[^>]*>`).FindAllString(html, -1), "")
	return regexp.MustCompile(`="[^"]*"`).ReplaceAllString(tags, `=""`)
}

func TestToHTMLSanitiseIdempotent(t *testing.T) {
	r := rand.New(rand.NewSource(11))
	for i := 0; i < 200; i++ {
		d := randKBDoc(r)
		n1, err := Normalize(mustJSON(d), Options{Profile: ProfileDocument})
		if err != nil {
			continue
		}
		n2, err := Normalize(mustJSON(n1.Canonical), Options{Profile: ProfileDocument})
		if err != nil || string(n1.Canonical.Doc) != string(n2.Canonical.Doc) {
			t.Fatalf("not idempotent: %v", err)
		}
		a, _ := ToHTML(n1.Canonical, HTMLOptions{Profile: HTMLKBPublic})
		b, _ := ToHTML(n2.Canonical, HTMLOptions{Profile: HTMLKBPublic})
		if a != b {
			t.Fatal("html differs after re-normalisation")
		}
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func TestToHTMLDropsUnknownNodesDirectly(t *testing.T) {
	root := map[string]any{"type": "doc", "content": []any{
		map[string]any{"type": "iframe", "content": []any{map[string]any{"type": "text", "text": "secret"}}},
		map[string]any{"type": "paragraph", "content": []any{
			map[string]any{"type": "text", "text": "ok", "marks": []any{map[string]any{"type": "onclick", "attrs": map[string]any{"href": "javascript:x"}}}},
			map[string]any{"type": "embed"},
		}},
	}}
	out, err := renderRoot(root, HTMLOptions{Profile: HTMLKBPublic}, policies[HTMLKBPublic])
	if err != nil || out != "<p>ok</p>" {
		t.Fatalf("%q %v", out, err)
	}
}

func TestToHTMLPolicy(t *testing.T) {
	d := Doc{Schema: 1, Doc: json.RawMessage(docOf(para(link("https://e.org/x"), link("tel:+1"), link("mailto:a@b.example"))))}
	pub, _ := ToHTML(d, HTMLOptions{Profile: HTMLKBPublic})
	if !strings.Contains(pub, "https://e.org/x") || strings.Contains(pub, "tel:") || !strings.Contains(pub, "mailto:") {
		t.Fatal(pub)
	}
	rw, _ := ToHTML(d, HTMLOptions{Profile: HTMLKBPublic, LinkRewrite: func(h string) (string, bool) {
		return strings.Replace(h, "https://e.org/x", "/rewritten", 1), true
	}})
	if !strings.Contains(rw, `href="/rewritten"`) || strings.Contains(rw, "tel:") {
		t.Fatal(rw)
	}
	evil, _ := ToHTML(d, HTMLOptions{Profile: HTMLKBPublic, LinkRewrite: func(string) (string, bool) { return "javascript:x", true }})
	if strings.Contains(evil, "<a ") || !strings.Contains(pub, `rel="nofollow noopener noreferrer"`) || strings.Contains(pub, "target=") {
		t.Fatal(evil)
	}
	if _, err := ToHTML(d, HTMLOptions{}); err != ErrBadHTMLProfile {
		t.Fatal(err)
	}
	if out, _ := ToHTML(d, HTMLOptions{Profile: HTMLKBPublic, NoHeadingIDs: true}); strings.Contains(out, "id=") {
		t.Fatal(out)
	}
}

func TestToHTMLLimits(t *testing.T) {
	big := strings.Repeat("<", 600000)
	d := Doc{Schema: 1, Doc: json.RawMessage(docOf(para(txt(big))))}
	if _, err := ToHTML(d, HTMLOptions{Profile: HTMLKBPublic}); err != nil {
		wantErr(t, err, codeTooLarge, "")
	}
	deepQ := Doc{Schema: 1, Doc: json.RawMessage(docOf(nested(`{"type":"blockquote","content":[`, para(txt("x")), "]}", 25)))}
	if _, err := ToHTML(deepQ, HTMLOptions{Profile: HTMLKBPublic}); err != nil {
		wantErr(t, err, codeTooDeep, "")
	}
}

func FuzzToHTML(f *testing.F) {
	for _, h := range kbHostile() {
		f.Add(docOf(para(link(h)), para(txt(h))), uint8(1))
	}
	f.Add(docOf(`{"type":"image","attrs":{"file_id":"`+u1+`","alt":"\"><x"}}`), uint8(3))
	f.Fuzz(func(t *testing.T, doc string, p uint8) {
		o := HTMLOptions{Profile: HTMLProfile(p%3 + 1), FileURL: kbFileURL}
		out, err := ToHTML(Doc{Schema: 1, Doc: json.RawMessage(doc)}, o)
		if err != nil {
			return
		}
		if err := strictCheck(out); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	})
}
