package audit_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
)

func redact(t *testing.T, in string) string {
	t.Helper()
	out, err := audit.Redact(json.RawMessage(in))
	if err != nil {
		t.Fatalf("%s: %v", in, err)
	}
	return string(out)
}

// Secret-like keys lose their value at any depth, in any spelling; token-shaped values lose theirs under any key; everything else stays.
func TestRedactReplacesSecrets(t *testing.T) {
	for in, want := range map[string]string{
		`{"password":"hunter2","name":"Ana"}`:                                    `{"name":"Ana","password":"[redacted]"}`,
		`{"a":{"API_Key":"k","b":[{"client-secret":"s"}]}}`:                      `{"a":{"API_Key":"[redacted]","b":[{"client-secret":"[redacted]"}]}}`,
		`{"x":{"config_enc":{"k":1}},"Authorization":"Bearer abc"}`:              `{"Authorization":"[redacted]","x":{"config_enc":"[redacted]"}}`,
		`{"note":"Bearer abcdefgh12345678","ok":"bearer"}`:                       `{"note":"[redacted]","ok":"bearer"}`,
		`{"j":"ey` + `JhbGciOi.eyJzdWIiOiIx.c2ln","k":"sk` + `_live_abcdefgh1"}`: `{"j":"[redacted]","k":"[redacted]"}`,
		`{"pem":"-----BEGIN RSA PRIVATE KEY-----\nMIIB"}`:                        `{"pem":"[redacted]"}`,
		`{"cookie":null,"signingKey":1,"PassWd":true}`:                           `{"PassWd":"[redacted]","cookie":"[redacted]","signingKey":"[redacted]"}`,
	} {
		if got := redact(t, in); got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
	}
}

// Numbers without a canonical form become strings, deep containers become a marker, NUL and bad UTF-8 are replaced, and the result is stable.
func TestRedactMakesValuesCanonical(t *testing.T) {
	for in, want := range map[string]string{
		`{"f":1.5,"g":2.0,"h":1e30,"i":-0}`:       `{"f":"1.5","g":2,"h":"1e30","i":0}`,
		`{"s":"a\u0000b"}`:                        "{\"s\":\"a\uFFFDb\"}",
		`[[[[[[[[1]]]]]]],{"a":{"b":[2]}}]`:       `[[[[[[["[truncated]"]]]]]],{"a":{"b":[2]}}]`,
		`  `:                                      ``,
		`{"b":2,"a":{"d":1,"c":[true,null,"x"]}}`: `{"a":{"c":[true,null,"x"],"d":1},"b":2}`,
	} {
		got := redact(t, in)
		if got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
		if got != "" && redact(t, got) != got {
			t.Errorf("not stable: %s", got)
		}
	}
	for _, bad := range []string{`{"a":`, `{} {}`, `nope`} {
		if _, err := audit.Redact(json.RawMessage(bad)); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// A value over 16 KB as PostgreSQL prints it keeps its keys and short values: the longest strings are cut with a suffix first. Only a value that has no
// string to give is replaced by the marker that names the keys; one just under the bound stays whole.
func TestRedactBoundsTheSize(t *testing.T) {
	big := `{"b":"` + strings.Repeat("x", audit.MaxPayloadBytes) + `","a":1,"c":"short","p":"Bearer abcdefgh12345678"}`
	got := redact(t, big)
	var m map[string]any
	if err := json.Unmarshal([]byte(got), &m); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	b, _ := m["b"].(string)
	if m["a"] != float64(1) || m["c"] != "short" || m["_truncated"] != true || m["p"] != "[redacted]" || !strings.Contains(b, "…[truncated ") || !strings.HasSuffix(b, " bytes]") || len(got) > audit.MaxPayloadBytes {
		t.Errorf("got %.60s … %.30s (%d bytes)", got, b[len(b)-30:], len(got))
	}
	two := `["` + strings.Repeat("é", 6000) + `","` + strings.Repeat("y", 9000) + `",{"k":"` + strings.Repeat("z", 3000) + `"}]`
	if got := redact(t, two); len(got) > audit.MaxPayloadBytes || strings.Count(got, "…[truncated ") < 1 || !strings.Contains(got, `{"k":"zzz`) && !strings.Contains(got, `"k":"zz`) {
		t.Errorf("several strings: %d bytes %.50s", len(got), got)
	}
	many := "{"
	for i := 0; i < 400; i++ {
		many += `"k` + itoa(i) + `":"` + strings.Repeat("v", 70) + `",`
	}
	if got := redact(t, many+`"z":1}`); !strings.HasPrefix(got, `{"_truncated":true,"bytes":`) || !strings.Contains(got, `"keys":["k0","k1"`) {
		t.Errorf("no string can give enough: want the marker, got %.80s", got)
	}
	if got := redact(t, many+`"Bearer abcdefgh12345678":1}`); strings.Contains(got, "abcdefgh") || !strings.HasPrefix(got, `{"_truncated"`) {
		t.Errorf("a secret-shaped key name was listed in the marker: %.80s", got)
	}
	fit := `{"a":"` + strings.Repeat("x", audit.MaxPayloadBytes-10) + `"}`
	if got := redact(t, fit); !strings.HasPrefix(got, `{"a":"xxx`) || strings.Contains(got, "_truncated") {
		t.Errorf("a value that fits was truncated: %.40s", got)
	}
	spaces := "[" + strings.Repeat("1,", 6000) + "1]" // 12,001 bytes canonical, 18,001 as jsonb prints it
	if got := redact(t, spaces); !strings.HasPrefix(got, `{"_truncated"`) {
		t.Errorf("jsonb spacing not counted: %.40s", got)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestCutKeepsWholeCharacters(t *testing.T) {
	if got := audit.Cut("é😀é", 2); got != "é😀" {
		t.Errorf("%q", got)
	}
	if got := audit.Cut("a\x00b\xffc", 9); got != "a\uFFFDb\uFFFDc" {
		t.Errorf("%q", got)
	}
}

func TestIdempotencyIDIsStableAndSeparated(t *testing.T) {
	ws, other, tg := uuid.MustParse("00000000-0000-0000-0000-0000000000a1"), uuid.MustParse("00000000-0000-0000-0000-0000000000a2"), uuid.MustParse("00000000-0000-0000-0000-0000000000b1")
	base := audit.IdempotencyID(ws, "req", "x.y", tg)
	if base != audit.IdempotencyID(ws, "req", "x.y", tg) || base == uuid.Nil {
		t.Fatal("not stable")
	}
	for name, id := range map[string]uuid.UUID{"ws": audit.IdempotencyID(other, "req", "x.y", tg), "request": audit.IdempotencyID(ws, "req2", "x.y", tg),
		"action": audit.IdempotencyID(ws, "req", "x.z", tg), "target": audit.IdempotencyID(ws, "req", "x.y", uuid.Nil),
		"split a": audit.IdempotencyID(ws, "reqx", ".y", tg), "split b": audit.IdempotencyID(ws, "re", "qx.y", tg)} {
		if id == base {
			t.Errorf("%s does not change the id", name)
		}
	}
}
