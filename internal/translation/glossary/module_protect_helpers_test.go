package glossary

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

const bothDoc = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Open the "},` +
	`{"type":"text","text":"backlog now","marks":[{"type":"bold"}]},{"type":"text","text":" and see "},` +
	`{"type":"mention","attrs":{"id":"u1"}},{"type":"text","text":" about Draqen."}]}]}`

var modes = []segment.Mode{segment.Plain, segment.XML}

func plainBlock(t testing.TB, s string, m segment.Mode) segment.Block {
	t.Helper()
	b, err := segment.ExtractText(s, segment.Options{Mode: m})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func docBlock(t testing.TB, doc string, m segment.Mode) segment.Block {
	t.Helper()
	ex, err := segment.Extract([]byte(doc), segment.Options{Mode: m})
	if err != nil || len(ex.Blocks) != 1 {
		t.Fatalf("extract: %v", err)
	}
	return ex.Blocks[0]
}

func repl(lang, term string) Rule {
	return Rule{Action: ActionReplace, Replacements: map[string]string{lang: term}}
}

func plan(a *Automaton, r Rules, target string, m segment.Mode) Plan {
	return Plan{Auto: a, Rules: r, Target: target, Mode: m}
}

func protect(t testing.TB, b segment.Block, pl Plan) Protected {
	t.Helper()
	p, err := Protect(b, pl)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// fake is a Translator driven by a function of the call number (from 1).
type fake struct {
	fn    func(n int, text string, req Request) (string, error)
	texts []string
	reqs  []Request
}

func (f *fake) Translate(_ context.Context, text string, req Request) (string, error) {
	f.texts, f.reqs = append(f.texts, text), append(f.reqs, req)
	return f.fn(len(f.texts), text, req)
}

func identity(_ int, text string, _ Request) (string, error) { return text, nil }

func input(b segment.Block, a *Automaton, r Rules, m segment.Mode) Input {
	return Input{Block: b, Source: "en", Target: "es", Mode: m, Auto: a, Rules: r}
}
