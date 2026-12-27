package search

import (
	"testing"

	"github.com/google/uuid"
)

func TestParseKeyForms(t *testing.T) {
	team := uuid.New()
	for _, raw := range []string{"dq123", "DQ 123", "dq-123"} {
		got, ok := ParseKey(raw, nil)
		if !ok || got.TeamKey != "DQ" || got.Number != 123 {
			t.Fatalf("%q = %#v, %v", raw, got, ok)
		}
	}
	if _, ok := ParseKey("#123", nil); ok {
		t.Fatal("number shorthand without team context was accepted")
	}
	got, ok := ParseKey("#123", &team)
	if !ok || got.TeamKey != "" || got.Number != 123 {
		t.Fatalf("scoped shorthand = %#v, %v", got, ok)
	}
}
