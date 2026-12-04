package definition

import (
	"os"
	"strings"
	"testing"

	"bytes"
)

const head = `{"v":1,"trigger":{"type":"issue_created"},"steps":`

func refused(t *testing.T, name, raw string) {
	t.Helper()
	if _, err := Decode([]byte(raw)); err == nil {
		t.Errorf("%s: accepted: %s", name, raw)
	}
}

func TestDuplicateKeysRefused(t *testing.T) {
	refused(t, "merged trigger", `{"v":1,"trigger":{"type":"issue_created","schedule":{"kind":"invalid"}},"trigger":{"type":"issue_created"},"steps":[]}`)
	refused(t, "top level v", `{"v":1,"v":1,"trigger":{"type":"issue_created"},"steps":[]}`)
	refused(t, "escaped equal", head+`[{"id":"a","\u0069d":"b","kind":"delay"}]}`)
	refused(t, "nested in layout", head+`[],"layout":{"a":{"x":1,"x":2}}}`)
	refused(t, "in params", head+`[{"id":"a","kind":"action","params":{"k":1,"k":2}}]}`)
	refused(t, "in array element", head+`[{"id":"a","kind":"action","params":{"l":[{"k":1,"k":1}]}}]}`)
	if _, err := Decode([]byte(head + `[{"id":"a","kind":"action","params":{"k":{"k":1}}}]}`)); err != nil {
		t.Fatalf("same key in different objects is fine: %v", err)
	}
}

func TestInvalidTextRefused(t *testing.T) {
	refused(t, "byte 0xff", head+"[],\"layout\":{\"x\":\"a\xffb\"}}")
	refused(t, "lone high surrogate", head+`[],"layout":{"x":"\ud800"}}`)
	refused(t, "lone low surrogate", head+`[],"layout":{"x":"\udc00"}}`)
	refused(t, "high then non low", head+`[],"layout":{"x":"\ud800\u0041"}}`)
	refused(t, "surrogate in key", head+`[],"layout":{"\ud800":1}}`)
	if _, err := Decode([]byte(head + `[],"layout":{"x":"\ud83d\ude00 é"}}`)); err != nil {
		t.Fatalf("valid pair: %v", err)
	}
	if _, err := Hash([]byte("{\"a\":\"\xff\"}")); err == nil {
		t.Fatal("Hash accepted invalid UTF-8")
	}
	if _, err := Hash([]byte(`{"a":1,"\u0061":2}`)); err == nil {
		t.Fatal("Hash accepted duplicate keys")
	}
}

func TestEncodeNeverExpands(t *testing.T) {
	for _, s := range []string{"<", ">", "&", "\u2028", "\u2029"} {
		raw := []byte(head + `[],"layout":{"text":"` + strings.Repeat(s, 40000) + `"}}`)
		d, err := Decode(raw)
		if err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		enc, err := Encode(d)
		if err != nil || len(enc) > len(raw) {
			t.Fatalf("%q: encode %d bytes from %d: %v", s, len(enc), len(raw), err)
		}
		if _, err := HashOf(d); err != nil {
			t.Fatalf("%q: HashOf: %v", s, err)
		}
	}
	lab := head + `[{"id":"a","kind":"action","type":"` + strings.Repeat("\u2028", 80000) + `"}]}`
	if d, err := Decode([]byte(lab)); err == nil {
		if _, err := Encode(d); err != nil {
			t.Fatalf("string field expansion: %v", err)
		}
	}
}

func TestHashPathsAgree(t *testing.T) {
	docs := []string{head + `[],"layout":null}`, head + `[{"id":"a","kind":"action","params":{},"recheck":false}]}`,
		`{"v":1,"trigger":{"type":"schedule","schedule":{"kind":"relative_to_field","relative":{}}},"steps":[]}`}
	for _, raw := range fixtures(t) {
		docs = append(docs, string(raw))
	}
	for _, raw := range docs {
		d, err := Decode([]byte(raw))
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		a, _ := Hash([]byte(raw))
		b, err := HashOf(d)
		enc, _ := Encode(d)
		c, _ := Canonical([]byte(raw))
		if err != nil || a != b || !bytes.Equal(enc, c) {
			t.Fatalf("paths disagree for %s: %s vs %s", raw, a, b)
		}
	}
}

func TestTrailingTokensRefused(t *testing.T) {
	for _, in := range []string{`{}]`, `{}}`, `[]]`, `true}`, `{} {}`, `1 2`, `{}x`} {
		if _, err := Canonical([]byte(in)); err == nil {
			t.Errorf("Canonical accepted %q", in)
		}
		if _, err := Hash([]byte(in)); err == nil {
			t.Errorf("Hash accepted %q", in)
		}
	}
}

func TestErrorTextHasNoLocalPath(t *testing.T) {
	_, err := Decode([]byte(`{"v":2,"trigger":{"type":"issue_created"},"steps":[]}`))
	wd, _ := os.Getwd()
	if err == nil || strings.Contains(err.Error(), "file:") || strings.Contains(err.Error(), wd) {
		t.Fatalf("error leaks a local path: %v", err)
	}
}
