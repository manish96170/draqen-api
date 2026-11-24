package jobs

import (
	"context"
	"testing"
)

func TestRegistryLookupAndRefusals(t *testing.T) {
	r := NewRegistry()
	h := func(context.Context, Run) error { return nil }
	r.Register("a.b", h)
	if _, ok := r.Lookup("a.b"); !ok {
		t.Fatal("registered kind not found")
	}
	if _, ok := r.Lookup("a.c"); ok {
		t.Fatal("unknown kind found")
	}
	for name, f := range map[string]func(){
		"duplicate": func() { r.Register("a.b", h) },
		"empty":     func() { r.Register("", h) },
		"nil":       func() { r.Register("x.y", nil) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s registration did not panic", name)
				}
			}()
			f()
		}()
	}
}
