package smart

import (
	"encoding/json"
	"math/rand"
	"strings"
	"testing"
)

func containsAny(s, chars string) bool { return strings.ContainsAny(s, chars) }

func validJSONString(s string) bool { return json.Valid([]byte(`"` + s + `"`)) }

// containsUnescaped reports a special character not preceded by an odd number of backslashes.
func containsUnescaped(s, chars string) bool {
	slashes := 0
	for _, r := range s {
		if r == '\\' {
			slashes++
			continue
		}
		if strings.ContainsRune(chars, r) && slashes%2 == 0 {
			return true
		}
		slashes = 0
	}
	return false
}

func randString(r *rand.Rand, alphabet []rune, n int) string {
	out := make([]rune, n)
	for i := range out {
		out[i] = alphabet[r.Intn(len(alphabet))]
	}
	return string(out)
}

// A random template never panics, and evaluating it twice gives the same result.
func TestRandomTemplatesNeverPanicAndAreDeterministic(t *testing.T) {
	r := rand.New(rand.NewSource(42))
	alphabet := []rune(`{{}}|:."\[]  abcdefghijklmnopqrstuvwxyz_0123456789-é` + "\n")
	words := []string{"{{", "}}", "issue.key", "issue.labels[0]", "|upper", "|default:\"x\"", "|date:\"YYYY\"", "\\{{", "|json"}
	parsed := 0
	for i := 0; i < 20000; i++ {
		src := randString(r, alphabet, r.Intn(40))
		if i%2 == 0 {
			src = words[r.Intn(len(words))] + src + words[r.Intn(len(words))]
		}
		tpl, err := Parse(src)
		if err != nil {
			continue
		}
		parsed++
		for _, sink := range allSinks {
			a, errA := tpl.Eval(fuzzEnv(false), sink)
			b, errB := tpl.Eval(fuzzEnv(false), sink)
			if codeOf(errA) != codeOf(errB) || a.Text != b.Text {
				t.Fatalf("%q differs between runs on %s", src, sink)
			}
		}
	}
	if parsed < 1000 {
		t.Fatalf("only %d random templates parsed: the generator is too weak to prove anything", parsed)
	}
}

// Escaping once or any number of times through the escape filter gives the sink's own escaping.
func TestEscapeFilterIdempotent(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	alphabet := []rune("ab<>&\"'\\*_[]()@:#-. \n\t\x00\x1fé😀{}")
	filters := map[Sink]string{SinkSlack: "slack_escape", SinkHTML: "html_escape", SinkMarkdown: "markdown_escape"}
	for i := 0; i < 500; i++ {
		env, _, p := newEnv(t)
		p.vals["issue.rand"] = Str(randString(r, alphabet, r.Intn(30)))
		for sink, f := range filters {
			plain := evalWith(t, env, `{{issue.rand}}`, sink)
			once := evalWith(t, env, `{{issue.rand|`+f+`}}`, sink)
			twice := evalWith(t, env, `{{issue.rand|`+f+`|`+f+`|`+f+`}}`, sink)
			if plain != once || once != twice {
				t.Fatalf("%s: %q %q %q", sink, plain, once, twice)
			}
		}
	}
}

func evalWith(t *testing.T, env *Env, src string, sink Sink) string {
	t.Helper()
	res, err := mustParse(t, src).Eval(env, sink)
	if err != nil {
		t.Fatal(err)
	}
	return res.Text
}

// Escape never lets a special character through, on random input of every sink.
func TestEscapeInvariantsRandom(t *testing.T) {
	r := rand.New(rand.NewSource(99))
	alphabet := []rune("a<>&\"'\\*_[]()@here channel:#-.\n\t\r\x00\x1b\u2028é")
	for i := 0; i < 5000; i++ {
		s := randString(r, alphabet, r.Intn(40))
		if containsAny(Escape(SinkHTML, s), `<>"'`) || containsAny(Escape(SinkSlack, s), "<>") ||
			containsAny(Escape(SinkJSON, s), "<>&\n\r\t") || containsUnescaped(Escape(SinkMarkdown, s), "<>[]()*_`#") ||
			!validJSONString(Escape(SinkJSON, s)) {
			t.Fatalf("special character survived for %q", s)
		}
	}
}
