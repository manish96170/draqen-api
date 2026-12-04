package definition

import (
	"bytes"
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

const goldenHash = "1d896141a0d97cfc893ac5b7662c1cad2a447d176f8232f90b4703fd269f07f2"

func TestHashGolden(t *testing.T) {
	got, err := Hash(fixtures(t)["reopen_on_customer_reply.json"])
	if err != nil || got != goldenHash {
		t.Fatalf("hash form changed or unset: %s (%v)", got, err)
	}
}

func TestHashIgnoresKeyOrderAndWhitespace(t *testing.T) {
	a := []byte(`{"v":1,"trigger":{"type":"issue_created","filters":{"b":1,"a":[1,2]}},"steps":[{"id":"x","kind":"delay","duration":"PT1H"}]}`)
	b := []byte("{\n \"steps\": [ {\"duration\":\"PT1H\", \"kind\":\"delay\", \"id\":\"x\"} ],\n \"trigger\": {\"filters\": {\"a\": [1, 2], \"b\": 1}, \"type\": \"issue_created\"}, \"v\": 1}")
	ha, err1 := Hash(a)
	hb, err2 := Hash(b)
	if err1 != nil || err2 != nil || ha != hb {
		t.Fatalf("reordered keys must hash equal: %s %s %v %v", ha, hb, err1, err2)
	}
}

func TestHashManyKeysShuffled(t *testing.T) {
	keys := make([]string, 40)
	for i := range keys {
		keys[i] = fmt.Sprintf("k%02d", i)
	}
	build := func(order []string) []byte {
		var sb strings.Builder
		sb.WriteString(`{"v":1,"trigger":{"type":"issue_created"},"steps":[],"layout":{`)
		for i, k := range order {
			if i > 0 {
				sb.WriteByte(',')
			}
			fmt.Fprintf(&sb, `"%s":%d`, k, len(k))
		}
		sb.WriteString("}}")
		return []byte(sb.String())
	}
	want, _ := Hash(build(keys))
	r := rand.New(rand.NewSource(7))
	for i := 0; i < 20; i++ {
		order := append([]string(nil), keys...)
		r.Shuffle(len(order), func(a, b int) { order[a], order[b] = order[b], order[a] })
		if got, _ := Hash(build(order)); got != want {
			t.Fatalf("shuffle %d changed the hash", i)
		}
	}
}

func TestHashDetectsEveryValueChange(t *testing.T) {
	base := `{"v":1,"trigger":{"type":"issue_created","filters":{"a":1}},"steps":[{"id":"x","kind":"action","type":"notify","params":{"to":["a","b"]}}]}`
	want, _ := Hash([]byte(base))
	for name, edit := range map[string][2]string{
		"trigger type":   {`"issue_created"`, `"issue_updated"`},
		"filter number":  {`"a":1`, `"a":2`},
		"node id":        {`"id":"x"`, `"id":"y"`},
		"kind":           {`"kind":"action"`, `"kind":"delay"`},
		"action type":    {`"type":"notify"`, `"type":"issue.comment.add"`},
		"array order":    {`["a","b"]`, `["b","a"]`},
		"array element":  {`["a","b"]`, `["a","c"]`},
		"added key":      {`"steps":[`, `"layout":{},"steps":[`},
		"removed step":   {`{"id":"x","kind":"action","type":"notify","params":{"to":["a","b"]}}`, ``},
		"key renamed":    {`"params"`, `"param"`},
		"bool in params": {`"to":["a","b"]`, `"to":["a","b"],"on":true`},
	} {
		got, err := Hash([]byte(strings.Replace(base, edit[0], edit[1], 1)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got == want {
			t.Fatalf("%s: change not detected", name)
		}
	}
}

func TestCanonicalForm(t *testing.T) {
	got, err := Canonical([]byte(`{ "b" : "<&>é", "a" : [ 1 , 2.50 , null , true ], "c": {"z":1,"y":{}} }`))
	want := `{"a":[1,25e-1,null,true],"b":"<&>é","c":{"y":{},"z":1}}`
	if err != nil || string(got) != want {
		t.Fatalf("got %s want %s (%v)", got, want, err)
	}
	if bytes.Contains(got, []byte(`\u003c`)) {
		t.Fatal("HTML escaping must be off")
	}
}

func TestHashLargeNumbersKeepDigits(t *testing.T) {
	a, _ := Hash([]byte(`{"v":1,"trigger":{"type":"issue_created","filters":{"n":9007199254740993}},"steps":[]}`))
	b, _ := Hash([]byte(`{"v":1,"trigger":{"type":"issue_created","filters":{"n":9007199254740992}},"steps":[]}`))
	if a == b {
		t.Fatal("numbers must not pass through float64")
	}
}

func TestHashOfMatchesHashOfEncoding(t *testing.T) {
	for name, raw := range fixtures(t) {
		d, err := Decode(raw)
		if err != nil {
			t.Fatal(err)
		}
		fromDoc, err1 := HashOf(d)
		enc, _ := Encode(d)
		fromEnc, err2 := Hash(enc)
		if err1 != nil || err2 != nil || fromDoc != fromEnc {
			t.Fatalf("%s: HashOf %s vs Hash(Encode) %s", name, fromDoc, fromEnc)
		}
		fromRaw, _ := Hash(raw)
		if fromRaw != fromDoc {
			t.Fatalf("%s: fixture has only known fields, so raw and typed hashes must agree", name)
		}
	}
}

func TestHashRefusesBadInput(t *testing.T) {
	for _, in := range []string{``, `{`, `{} {}`, `{"a":1,}`} {
		if _, err := Hash([]byte(in)); err == nil {
			t.Fatalf("%q accepted", in)
		}
	}
	if _, err := Hash([]byte(repeat("[", 50000))); err == nil {
		t.Fatal("bracket bomb accepted")
	}
}

func TestCanonicalEscapes(t *testing.T) {
	got, err := Canonical([]byte(`["\u0001\n\r\t\b\f\"\\\u007f\u2028\u00e9\ud83d\ude00"]`))
	want := "[\"\\u0001\\n\\r\\t\\b\\f\\\"\\\\\x7f\u2028\u00e9\U0001F600\"]"
	if err != nil || string(got) != want {
		t.Fatalf("got %q want %q (%v)", got, want, err)
	}
}
