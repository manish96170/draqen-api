package richtext

import (
	"strings"
	"testing"
)

func TestWriterEscapesDefenceInDepth(t *testing.T) {
	root := map[string]any{"type": "doc", "content": []any{
		map[string]any{"type": "codeBlock", "attrs": map[string]any{"language": `"><script>x</script>`},
			"content": []any{map[string]any{"type": "text", "text": "c"}}},
		map[string]any{"type": "heading", "attrs": map[string]any{"level": float64(1)},
			"content": []any{map[string]any{"type": "text", "text": `"><img src=x onerror=y>`}}},
	}}
	out, err := renderRoot(root, HTMLOptions{Profile: HTMLKBPublic}, policies[HTMLKBPublic])
	if err != nil {
		t.Fatal(err)
	}
	if err := strictCheck(out); err != nil || strings.Contains(out, "<script") {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, `class="language-&#34;&gt;&lt;script&gt;`) {
		t.Fatalf("language not escaped: %s", out)
	}
	if !strings.Contains(out, `id="img-src-x-onerror-y"`) {
		t.Fatalf("slug id: %s", out)
	}
	if got := idAttr(`x" onclick="y`); got != ` id="x&#34; onclick=&#34;y"` {
		t.Fatalf("id not escaped: %s", got)
	}
}
