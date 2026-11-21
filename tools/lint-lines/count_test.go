package main

import "testing"

func TestCountCode(t *testing.T) {
	src := "package x\n\n// c\n/* a\nb */\nvar a = 1 // t\n/* z */ var b = 2\n"
	if got := countCode(src); got != 3 {
		t.Fatalf("got %d, want 3", got)
	}
}

func TestLimitFor(t *testing.T) {
	if l, _ := limitFor("internal/issues/handler_create.go"); l != handlerLimit {
		t.Fatalf("handler limit %d", l)
	}
	if l, _ := limitFor("internal/issues/service_create.go"); l != defaultLimit {
		t.Fatalf("default limit %d", l)
	}
	if !excluded("internal/gen/routes_gen.go") || excluded("internal/issues/ports.go") {
		t.Fatal("exclusion mismatch")
	}
}
