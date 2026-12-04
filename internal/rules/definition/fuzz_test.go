package definition

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func seeds(f *testing.F) {
	files, _ := filepath.Glob("testdata/fixtures/*.json")
	for _, p := range files {
		b, _ := os.ReadFile(p)
		f.Add(b)
	}
	for _, s := range []string{
		`{"v":1,"trigger":{"type":"issue_created"},"steps":[{"id":"a","kind":"condition","Kind":"action"}]}`,
		`{"v":1,"trigger":{"type":"issue_created"},"trigger":{"type":"issue_created"},"steps":[]}`,
		`{"v":1,"trigger":{"type":"issue_created"},"steps":[],"layout":{"x":"\ud800"}}`,
		`{"v":1.0,"trigger":{"type":"issue_created"},"steps":[]}`,
		`{"v":1,"trigger":{"type":"issue_created"},"steps":[],"future":1e999}`,
		`{"v":1,"trigger":{"type":"schedule","schedule":{"kind":"interval","interval_s":9223372036854775808}},"steps":[]}`,
		`{"v":1,"trigger":{"type":"issue_created"},"steps":[{"id":"a","kind":"if","then":[]}]}`,
		"{\"v\":1,\"trigger\":{\"type\":\"issue_created\"},\"steps\":[],\"layout\":{\"x\":\"\xff\"}}", `{}]`, `[`,
	} {
		f.Add([]byte(s))
	}
}

// FuzzDecode: an accepted document round-trips, and both hash paths and the canonical form agree.
func FuzzDecode(f *testing.F) {
	seeds(f)
	f.Fuzz(func(t *testing.T, raw []byte) {
		d, err := Decode(raw)
		if err != nil {
			return
		}
		enc, err := Encode(d)
		if err != nil {
			t.Fatalf("accepted but cannot encode: %v", err)
		}
		again, err := Decode(enc)
		if err != nil || !reflect.DeepEqual(d, again) {
			t.Fatalf("round trip differs: %v", err)
		}
		c, _ := Canonical(raw)
		a, _ := Hash(raw)
		b, err := HashOf(d)
		if err != nil || a != b || !bytes.Equal(enc, c) {
			t.Fatalf("hash paths differ: %s %s %v", a, b, err)
		}
	})
}

// FuzzCanonical: Canonical never panics and is idempotent.
func FuzzCanonical(f *testing.F) {
	seeds(f)
	f.Fuzz(func(t *testing.T, raw []byte) {
		c, err := Canonical(raw)
		if err != nil {
			return
		}
		c2, err := Canonical(c)
		if err != nil || !bytes.Equal(c, c2) {
			t.Fatalf("not idempotent: %v", err)
		}
	})
}
