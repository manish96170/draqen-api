package segment

import (
	"reflect"
	"strings"
	"testing"
)

const sample = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Read "},` +
	`{"type":"text","text":"this page","marks":[{"type":"link","attrs":{"href":"https://a.example/x?y=1"}},{"type":"bold"}]},` +
	`{"type":"text","text":" now, "},{"type":"mention","attrs":{"user_id":"u1","label":"Ana"}},{"type":"text","text":" see https://b.example/z"}]}]}`

func TestRebuildTranslatedTextKeepsMarksAndAtoms(t *testing.T) {
	for _, m := range bothModes {
		ex := mustExtract(t, sample, Options{Mode: m})
		b := ex.Blocks[0]
		_, pLit := firstToken(t, b.Source, Atom, KindProtected)
		if !pLit || !b.Translatable {
			t.Fatalf("block = %+v", b)
		}
		tr := mapText(b.Source, func(s string) string {
			return strings.NewReplacer("Read", "اقرأ", "this page", "本ページ", "now,", "ahora,", "see", "שלום").Replace(s)
		})
		out := decode(t, mustRebuild(t, ex, []string{tr}))
		kids := out.(map[string]any)["content"].([]any)[0].(map[string]any)["content"].([]any)
		var texts []string
		for _, k := range kids {
			if n := k.(map[string]any); n["type"] == "text" {
				texts = append(texts, n["text"].(string))
			}
		}
		if got := strings.Join(texts, "|"); got != "اقرأ |本ページ| ahora, | שלום https://b.example/z" {
			t.Fatalf("mode %d texts = %q", m, got)
		}
		orig := decode(t, sample).(map[string]any)["content"].([]any)[0].(map[string]any)["content"].([]any)
		if !reflect.DeepEqual(kids[1].(map[string]any)["marks"], orig[1].(map[string]any)["marks"]) ||
			!reflect.DeepEqual(kids[3], orig[3]) {
			t.Fatalf("marks or mention changed: %v", kids)
		}
	}
}

func TestMovedAtomAndLiteralKeepOwnMarks(t *testing.T) {
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"go to https://a.example now","marks":[{"type":"bold"}]}]}]}`
	ex := mustExtract(t, doc, Options{})
	// the translator moved the URL out of the run: it keeps its own bold mark
	out := mustRebuild(t, ex, []string{"\u27e6p1\u27e7 \u27e6r0\u27e7ir ahora\u27e6/r0\u27e7"})
	if !strings.Contains(out, `"text":"https://a.example"`) {
		t.Fatal(out)
	}
	if strings.Count(out, `"bold"`) != 2 {
		t.Fatalf("both texts must be bold: %s", out)
	}
}

func TestRebuildRejectsDamagedAndMismatched(t *testing.T) {
	ex := mustExtract(t, sample, Options{})
	b := ex.Blocks[0]
	if _, err := Rebuild(ex, nil); code(err) != CodeCount {
		t.Fatalf("count: %v", err)
	}
	if _, err := Rebuild(ex, []string{strings.Replace(b.Source, "\u27e6p", "\u27e6q", 1)}); code(err) == "" {
		t.Fatal("damaged token accepted")
	}
	if _, err := Rebuild(nil, nil); err != ErrNilExtraction {
		t.Fatal(err)
	}
	if _, err := Rebuild(&Extraction{}, nil); err != ErrNilExtraction {
		t.Fatal(err)
	}
}

func TestSourceNotChangedByRebuild(t *testing.T) {
	ex := mustExtract(t, sample, Options{})
	before := mustRebuild(t, ex, sources(ex))
	_ = mustRebuild(t, ex, []string{mapText(ex.Blocks[0].Source, strings.ToUpper)})
	if mustRebuild(t, ex, sources(ex)) != before {
		t.Fatal("Rebuild mutated the extraction")
	}
}

func TestExtractText(t *testing.T) {
	b, err := ExtractText("Mail a@b.example & <b>", Options{Mode: XML})
	if err != nil || b.Source != `Mail <x id="p0"/> &amp; &lt;b&gt;` || len(b.Runs) != 0 || !b.Translatable {
		t.Fatalf("%+v %v", b, err)
	}
	if b, _ := ExtractText("https://x.example", Options{}); b.Translatable {
		t.Fatal("a lone URL has nothing to translate")
	}
}

func TestCodeAtomIsNeverMerged(t *testing.T) {
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"a","marks":[{"type":"code"}]},` +
		`{"type":"text","text":"b","marks":[{"type":"code"}]}]}]}`
	ex := mustExtract(t, doc, Options{})
	if got := mustRebuild(t, ex, sources(ex)); strings.Count(got, `"type":"code"`) != 2 {
		t.Fatalf("code nodes merged: %s", got)
	}
}

func TestSelfCheckCatchesAForgedSource(t *testing.T) {
	b := newBuilder(Options{})
	b.run("hello", nil)
	b.blk.Source = "hello \u27e6p5\u27e7"
	if err := b.selfCheck(); code(err) != CodeCollision {
		t.Fatalf("got %v", err)
	}
	b.blk.Source = "hello"
	b.blk.Atoms[0] = Held{Text: "x"}
	if err := b.selfCheck(); code(err) != CodeCollision {
		t.Fatalf("a missing token must collide: %v", err)
	}
}
