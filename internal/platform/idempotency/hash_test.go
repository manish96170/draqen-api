package idempotency

import (
	"bytes"
	"testing"

	"github.com/google/uuid"
)

func TestCanonicalJSONVectors(t *testing.T) {
	for in, want := range map[string]string{
		`{"b":1,"a":[true,null,"x"]}`:                `{"a":[true,null,"x"],"b":1}`,
		`{ "n": 1.0, "m": 1e2, "z": -0, "q": 0.5 }`:  `{"m":100,"n":1,"q":0.5,"z":0}`,
		`[1e21, 1e20, 0.000001, 1e-7, 123456789e-8]`: `[1e+21,100000000000000000000,0.000001,1e-7,1.23456789]`,
		`{"\u20ac":1,"\ud83d\ude00":2,"\ue000":3}`:   "{\"\u20ac\":1,\"\U0001f600\":2,\"\ue000\":3}",
		`"a\u0001\n\"\\/é"`:                          "\"a\\u0001\\n\\\"\\\\/é\"",
		`{"a":{"d":1,"c":2}}`:                        `{"a":{"c":2,"d":1}}`,
	} {
		got, ok := canonicalJSON([]byte(in))
		if !ok || string(got) != want {
			t.Errorf("%s: got %q ok=%v want %q", in, got, ok, want)
		}
	}
}

func TestCanonicalJSONRefusesWhatItCannotRepresent(t *testing.T) {
	for _, in := range []string{`{"a":1,"a":2}`, `1e999`, `{"a":1} x`, `{`, `[1,]`, ``, `{"a":1}{"b":2}`} {
		if _, ok := canonicalJSON([]byte(in)); ok {
			t.Errorf("%q must not canonicalise", in)
		}
	}
}

func TestRequestHashDifferences(t *testing.T) {
	p := map[string]string{"id": "1", "team": "a"}
	base := RequestHash("POST", "/v1/x/{id}", p, []byte(`{"a":1,"b":2}`))
	same := RequestHash("post", "/v1/x/{id}", map[string]string{"team": "a", "id": "1"}, []byte(` {"b":2.0,"a":1} `))
	if !bytes.Equal(base, same) || len(base) != 32 {
		t.Fatal("method case, parameter order, key order, whitespace and number spelling are not part of the hash")
	}
	for name, h := range map[string][]byte{
		"method":     RequestHash("PATCH", "/v1/x/{id}", p, []byte(`{"a":1,"b":2}`)),
		"template":   RequestHash("POST", "/v1/y/{id}", p, []byte(`{"a":1,"b":2}`)),
		"param":      RequestHash("POST", "/v1/x/{id}", map[string]string{"id": "2", "team": "a"}, []byte(`{"a":1,"b":2}`)),
		"param name": RequestHash("POST", "/v1/x/{id}", map[string]string{"id": "1", "tea": "ma"}, []byte(`{"a":1,"b":2}`)),
		"body":       RequestHash("POST", "/v1/x/{id}", p, []byte(`{"a":1,"b":3}`)),
		"absent":     RequestHash("POST", "/v1/x/{id}", p, nil),
		"null":       RequestHash("POST", "/v1/x/{id}", p, []byte(`null`)),
		"raw":        RequestHash("POST", "/v1/x/{id}", p, []byte(`{"a":1,"b":2`)),
		"duplicates": RequestHash("POST", "/v1/x/{id}", p, []byte(`{"a":1,"a":1,"b":2}`)),
	} {
		if bytes.Equal(base, h) {
			t.Errorf("%s must change the hash", name)
		}
	}
	if !bytes.Equal(RequestHash("POST", "r", nil, nil), RequestHash("POST", "r", nil, []byte(" \n"))) {
		t.Error("a blank body is an absent body")
	}
	if bytes.Equal(RequestHash("POST", "r", nil, nil), RequestHash("POST", "r", nil, []byte("null"))) {
		t.Error("absent and null differ")
	}
	if bytes.Equal(RequestHash("POST", "r", nil, []byte{0xff, 'a'}), RequestHash("POST", "r", nil, []byte{0xfe, 'a'})) {
		t.Error("invalid UTF-8 hashes as raw bytes, never as a replaced rune")
	}
}

func TestScopeAndKeyValidation(t *testing.T) {
	if Scope("post", "/v1/issues") != "http:POST /v1/issues" || Scope("", "/x") != "" || Scope("GET", "") != "" {
		t.Fatal("Scope")
	}
	if ExternalScope("inwh", "e1") != "inwh:e1" || ExternalScope("http", "x") != "" || ExternalScope("ext", "") != "" {
		t.Fatal("ExternalScope accepts only the four internal kinds")
	}
	ws := uuid.New()
	ok := Key{Workspace: ws, Credential: CredentialRef{Kind: "apikey", ID: "1"}, Scope: Scope("POST", "/v1/x"), Value: "k"}
	sys := Key{Workspace: ws, Credential: CredentialRef{Kind: "system"}, Scope: ExternalScope("ext", "mail"), Value: "k"}
	if !validKey(ok) || !validKey(sys) {
		t.Fatal("valid keys refused")
	}
	bad := map[string]Key{}
	add := func(n string, f func(k *Key), base Key) { k := base; f(&k); bad[n] = k }
	add("no workspace", func(k *Key) { k.Workspace = uuid.Nil }, ok)
	add("unknown kind", func(k *Key) { k.Credential.Kind = "share_link" }, ok)
	add("no id", func(k *Key) { k.Credential.ID = "" }, ok)
	add("system on http", func(k *Key) { k.Credential = CredentialRef{Kind: "system"} }, ok)
	add("user on internal scope", func(k *Key) { k.Credential = CredentialRef{Kind: "apikey", ID: "1"} }, sys)
	add("system with id", func(k *Key) { k.Credential.ID = "x" }, sys)
	add("bad scope", func(k *Key) { k.Scope = "other:x" }, sys)
	add("empty key", func(k *Key) { k.Value = "" }, ok)
	add("long key", func(k *Key) { k.Value = string(bytes.Repeat([]byte("k"), 256)) }, ok)
	add("control", func(k *Key) { k.Value = "a\nb" }, ok)
	for n, k := range bad {
		if validKey(k) {
			t.Errorf("%s must be refused", n)
		}
	}
}

func TestHashDistinguishesLargeIntegers(t *testing.T) {
	a := RequestHash("POST", "/x", nil, []byte(`{"amount":9007199254740992}`))
	b := RequestHash("POST", "/x", nil, []byte(`{"amount":9007199254740993}`))
	if bytes.Equal(a, b) {
		t.Fatal("two different int64 amounts hash the same")
	}
}
