package ports

import (
	"errors"
	"testing"
)

func TestNewCapsHasLimitAbsent(t *testing.T) {
	lim := map[Cap]int64{"max_batch": 10}
	c := NewCaps([]Cap{"a", "b"}, lim)
	lim["max_batch"] = 99
	if !c.Has("a") || !c.Has("b") || c.Has("c") {
		t.Fatalf("flags %v", c.Flags)
	}
	if v, ok := c.Limit("max_batch"); !ok || v != 10 {
		t.Fatalf("limit copy: %v %v", v, ok)
	}
	if _, ok := c.Limit("max_delay_s"); ok {
		t.Fatal("undeclared limit must report ok=false, not zero")
	}
	var zero Caps
	if zero.Has("a") {
		t.Fatal("zero Caps has no flag")
	}
	if _, ok := zero.Limit("x"); ok {
		t.Fatal("zero Caps has no limit")
	}
}

func TestCapsCloneIsDeep(t *testing.T) {
	c := NewCaps([]Cap{"a"}, map[Cap]int64{"n": 1})
	d := c.Clone()
	d.Flags["a"], d.Flags["z"], d.Limits["n"] = false, true, 7
	if !c.Has("a") || c.Has("z") || c.Limits["n"] != 1 {
		t.Fatalf("clone aliased: %+v", c)
	}
}

func TestCapsRequire(t *testing.T) {
	c := NewCaps([]Cap{"a"}, nil)
	if err := c.Require("p", "op", "a"); err != nil {
		t.Fatal(err)
	}
	err := c.Require("p", "op", "a", "b")
	if !errors.Is(err, ErrUnsupported) || KindOf(err) != KindUnsupported || err.Error() != "p.op: unsupported (capability b)" {
		t.Fatalf("got %v", err)
	}
}

func TestCapsValidateTable(t *testing.T) {
	cases := []struct {
		name string
		c    Caps
		ok   bool
	}{
		{"empty", Caps{}, true},
		{"known", NewCaps([]Cap{"a"}, map[Cap]int64{"n": 0}), true},
		{"unknown flag", NewCaps([]Cap{"typo"}, nil), false},
		{"unknown limit", NewCaps(nil, map[Cap]int64{"typo": 1}), false},
		{"limit name as flag", NewCaps([]Cap{"n"}, nil), false},
		{"flag name as limit", NewCaps(nil, map[Cap]int64{"a": 1}), false},
		{"negative limit", NewCaps(nil, map[Cap]int64{"n": -1}), false},
	}
	for _, tc := range cases {
		err := tc.c.Validate([]Cap{"a"}, []Cap{"n"})
		if (err == nil) != tc.ok || (err != nil && !errors.Is(err, ErrInvalid)) {
			t.Errorf("%s: err=%v", tc.name, err)
		}
	}
}
