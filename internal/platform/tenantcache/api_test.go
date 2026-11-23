package tenantcache

import (
	"crypto/rand"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
)

var (
	wsA = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	wsB = uuid.MustParse("22222222-2222-2222-2222-222222222222")
)

func TestKeyFormat(t *testing.T) {
	cases := []struct {
		kind  string
		parts []string
		want  string
	}{
		{"authz", nil, "t:" + wsA.String() + ":authz"},
		{"authz", []string{"u1"}, "t:" + wsA.String() + ":authz:u1"},
		{"authz", []string{"u1", "7"}, "t:" + wsA.String() + ":authz:u1:7"},
		{"authz", []string{""}, "t:" + wsA.String() + ":authz:"},
		{"a:b", []string{"100%"}, "t:" + wsA.String() + ":a%3Ab:100%25"},
	}
	for _, c := range cases {
		if got := Key(wsA, c.kind, c.parts...); got != c.want {
			t.Errorf("Key(%q,%q)=%q want %q", c.kind, c.parts, got, c.want)
		}
	}
}

func TestInvalidInputInBothModes(t *testing.T) {
	for _, c := range []struct {
		ws   uuid.UUID
		kind string
	}{{uuid.Nil, "k"}, {wsA, ""}, {uuid.Nil, ""}} {
		k1, k2 := Key(c.ws, c.kind, "p"), Key(c.ws, c.kind, "p")
		if !IsErrorKey(k1) || !IsErrorKey(k2) {
			t.Fatalf("not an error key: %q %q", k1, k2)
		}
		if k1 == k2 {
			t.Fatalf("error key shared between calls: %q", k1)
		}
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("MustKey(%v,%q) did not panic", c.ws, c.kind)
				}
			}()
			MustKey(c.ws, c.kind, "p")
		}()
	}
	if IsErrorKey(Key(wsA, "k")) {
		t.Fatal("valid key flagged as error")
	}
	if got := MustKey(wsA, "k", "p"); got != Key(wsA, "k", "p") {
		t.Fatalf("MustKey differs: %q", got)
	}
}

func TestNoCollisionAcrossPartSplits(t *testing.T) {
	a, b := Key(wsA, "k", "a:b"), Key(wsA, "k", "a", "b")
	if a == b {
		t.Fatalf("collision %q", a)
	}
	seen := map[string][]string{}
	for _, in := range [][]string{nil, {""}, {"", ""}, {"a"}, {"a:"}, {"a", ""}, {":a"}, {"", "a"}, {"%3A"}, {":"}, {"a%"}, {"a", "b"}, {"a:b"}, {"a%3Ab"}} {
		k := Key(wsA, "k", in...)
		if prev, dup := seen[k]; dup {
			t.Fatalf("%q and %q both give %q", prev, in, k)
		}
		seen[k] = in
	}
	if Key(wsA, "a:b") == Key(wsA, "a", "b") {
		t.Fatal("kind with ':' collides with kind plus part")
	}
}

func TestNeverServesAcrossTenants(t *testing.T) {
	for _, parts := range [][]string{nil, {"u1"}, {"u1", "x:y"}} {
		if Key(wsA, "k", parts...) == Key(wsB, "k", parts...) {
			t.Fatalf("same key for two workspaces, parts %q", parts)
		}
	}
	if !strings.HasPrefix(Key(wsA, "k", wsB.String()), "t:"+wsA.String()+":") {
		t.Fatal("workspace id is not the first segment")
	}
}

func TestEpochPartInvalidates(t *testing.T) {
	k5 := Key(wsA, "placement", strconv.FormatInt(5, 10))
	k6 := Key(wsA, "placement", strconv.FormatInt(6, 10))
	if k5 == k6 {
		t.Fatal("epoch bump keeps the key")
	}
}

func FuzzKeyInjective(f *testing.F) {
	f.Add("a:b", "c", "a", "b:c")
	f.Fuzz(func(t *testing.T, p1, p2, q1, q2 string) {
		same := p1 == q1 && p2 == q2
		if (Key(wsA, "k", p1, p2) == Key(wsA, "k", q1, q2)) != same {
			t.Fatalf("injectivity broken: %q %q vs %q %q", p1, p2, q1, q2)
		}
	})
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestErrorKeyKeepsWorkspaceWhenEntropyRepeats(t *testing.T) {
	old := rand.Reader
	rand.Reader = zeroReader{}
	defer func() { rand.Reader = old }()
	a, b := Key(wsA, ""), Key(wsB, "")
	if a == b || !strings.Contains(a, wsA.String()) || !IsErrorKey(a) {
		t.Fatalf("error keys collide or lose workspace: %q %q", a, b)
	}
}

func TestGuardRefusesErrorKeys(t *testing.T) {
	if Guard(MustKey(wsA, "k", "p")) != nil {
		t.Error("valid key refused")
	}
	for _, k := range []string{Key(uuid.Nil, "k"), Key(wsA, ""), Key(wsB, "", "x")} {
		if Guard(k) != ErrErrorKey {
			t.Errorf("error key %q accepted", k)
		}
	}
}
