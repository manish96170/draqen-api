package store

import (
	"testing"

	"github.com/google/uuid"
)

func TestForgetRemovesTheEvictionSlot(t *testing.T) {
	ws := uuid.MustParse("0000000a-0000-4000-8000-000000000001")
	d := newDedupe(2)
	d.claim(ws, "a")
	d.forget(ws, "a")
	d.claim(ws, "a")
	d.claim(ws, "b")
	if d.claim(ws, "a") {
		t.Fatal("a was evicted early by a stale slot")
	}
	if len(d.order) != 2 {
		t.Fatalf("order = %d", len(d.order))
	}
}
