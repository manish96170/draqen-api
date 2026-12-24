package filter

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// sqlTokens is the closed vocabulary of compiled text: registry columns, keywords, operators, typed placeholders and the vis marker.
var sqlTokens = regexp.MustCompile(`^(?:\s+|/\*vis\*/|\$\d+(?:::(?:uuid|int8|numeric|text|date|timestamptz|boolean)(?:\[\])*)?|[ai]\.[a-z_]+|[a-z_]+\.[a-z_]+|[A-Za-z_]+|'\\'|'customer_shared'|'none'|'ss'|\d+|[()=<>,*]+|::)`)

// onlyKnownTokens reports the first byte of sql that is not part of the closed vocabulary. A user byte would show as one.
func onlyKnownTokens(sql string) string {
	for rest := sql; rest != ""; {
		m := sqlTokens.FindString(rest)
		if m == "" {
			return rest
		}
		rest = rest[len(m):]
	}
	return ""
}

var hostile = []string{
	"'; DROP TABLE issues; --", "\" OR 1=1 --", "x' OR '1'='1", `\`, "50%_off", "%", "_", "a\x00b", strings.Repeat("A", 70000),
	"ǀ ＄1 ; ‘ ’ ＇ ＂ \u202e \u200b", "İ ı ß ς ſ K", "$1", "$$", "/*vis*/", "*/ OR TRUE /*", "\u0000", "\xff\xfe", "-- x", "e\u0301",
}

func TestHostileValuesNeverReachSQLText(t *testing.T) {
	for i, h := range hostile {
		for _, op := range []string{"eq", "neq", "contains", "containsIgnoreCase", "startsWith", "endsWith", "eqIgnoreCase", "notContains"} {
			c, err := compileAST(t, AST{"title": map[string]any{op: h}, "origin_source": map[string]any{"in": []any{h, "x"}}}, visTeams("t1"))
			if err != nil {
				continue
			}
			if rest := onlyKnownTokens(c.Where); rest != "" {
				t.Fatalf("#%d %s: unknown text %.60q in %.200s", i, op, rest, c.Where)
			}
			if strings.Contains(c.Where, h) && len(h) > 2 && h != visMarker {
				t.Fatalf("#%d %s: value in SQL text", i, op)
			}
			if strings.Count(c.Where, visMarker) != 1 {
				t.Fatalf("#%d %s: marker count", i, op)
			}
			if got := strings.Count(c.Where, "$"); got < len(c.Args) {
				t.Fatalf("#%d: %d placeholders for %d args", i, got, len(c.Args))
			}
		}
	}
}

func TestNULAndBadUTF8AreRefused(t *testing.T) {
	for _, h := range []string{"a\x00b", "\xff"} {
		if _, err := compileAST(t, AST{"title": map[string]any{"contains": h}}, visTeams("t1")); err == nil {
			t.Errorf("%q accepted", h)
		}
	}
}

func TestHostileFieldKeysAreRejected(t *testing.T) {
	for _, k := range []string{"title; DROP TABLE x", "i.title", "title\x00", "custom_fields.a b", "custom_fields.x'--", "1=1", "titIe"} {
		if _, err := compileAST(t, AST{k: map[string]any{"eq": "x"}}, visTeams("t1")); err == nil {
			t.Errorf("key %q accepted", k)
		}
	}
}

func TestLikeMetacharactersAreEscaped(t *testing.T) {
	cases := map[string]string{"contains": `%50\%\_x\\%`, "startsWith": `50\%\_x\\%`, "endsWith": `%50\%\_x\\`}
	for op, want := range cases {
		c, err := compileAST(t, AST{"origin_source": map[string]any{op: `50%_x\`}}, visTeams("t1"))
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Args[len(c.Args)-1]; got != want || !strings.Contains(c.Where, `LIKE $`) || !strings.Contains(c.Where, `ESCAPE '\'`) {
			t.Errorf("%s: arg %q where %s", op, got, c.Where)
		}
	}
}

func TestCaseFoldHappensInGoNotSQL(t *testing.T) {
	c, err := compileAST(t, AST{"title": map[string]any{"eqIgnoreCase": "STRASSE Ä"}}, visTeams("t1"))
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(c.Args[len(c.Args)-1]); got != "[strasse ä]" {
		t.Fatalf("needle %s", got)
	}
}

func FuzzCompile(f *testing.F) {
	for _, s := range hostile {
		f.Add("title", "contains", s, "origin_source", 1.0)
	}
	f.Add("priority", "in", "1", "estimate", 3.5)
	f.Add("due_date", "eq", "-P1D", "created_at", 0.0)
	f.Fuzz(func(t *testing.T, key, op, val, key2 string, num float64) {
		ast := AST{key: map[string]any{op: val}, "or": []any{AST{key2: map[string]any{"in": []any{val, num}}}, AST{"priority": map[string]any{"gte": num}}}}
		c, err := compileAST(t, ast, visTeams("t1"))
		if err != nil {
			if c.Where != "" || c.Args != nil {
				t.Fatal("output with an error")
			}
			return
		}
		if rest := onlyKnownTokens(c.Where); rest != "" {
			t.Fatalf("unknown text %.60q in %.300s", rest, c.Where)
		}
		maxN := 0
		for _, m := range regexp.MustCompile(`\$(\d+)`).FindAllStringSubmatch(c.Where, -1) {
			var n int
			_, _ = fmt.Sscan(m[1], &n)
			maxN = max(maxN, n)
		}
		if maxN != len(c.Args) || len(c.Args) > MaxCompiledArgs {
			t.Fatalf("placeholders %d args %d", maxN, len(c.Args))
		}
		if strings.Count(c.Where, visMarker) != 1 {
			t.Fatal("marker")
		}
	})
}
