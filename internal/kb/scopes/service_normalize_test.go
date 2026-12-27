package scopes_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/scopes"
)

func sid(n int) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte{byte(n), byte(n >> 8)}) }

func refs(t kb.ScopeType, from, to int) []scopes.Ref {
	var out []scopes.Ref
	for i := from; i < to; i++ {
		out = append(out, scopes.Ref{Type: t, ID: sid(i)})
	}
	return out
}

func TestNormalizeScopesDedupesAndOrders(t *testing.T) {
	a, b := sid(1), sid(2)
	if b.String() < a.String() {
		a, b = b, a
	}
	in := []scopes.Ref{{Type: kb.ScopeTier, ID: b}, {Type: kb.ScopeCustomer, ID: b}, {Type: kb.ScopeTier, ID: b}, {Type: kb.ScopeCustomer, ID: a}, {Type: kb.ScopeCustomer, ID: b}}
	want := []scopes.Ref{{Type: kb.ScopeCustomer, ID: a}, {Type: kb.ScopeCustomer, ID: b}, {Type: kb.ScopeTier, ID: b}}
	got, err := scopes.Normalize(in)
	if err != nil || len(got) != len(want) {
		t.Fatalf("got %v, %v", got, err)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("pos %d: got %v want %v", i, got[i], want[i])
		}
	}
	if len(in) != 5 || in[0].Type != kb.ScopeTier {
		t.Fatal("input was modified")
	}
}

func TestNormalizeScopesEmptyIsAllowed(t *testing.T) {
	for _, in := range [][]scopes.Ref{nil, {}} {
		got, err := scopes.Normalize(in)
		if err != nil || len(got) != 0 {
			t.Fatalf("got %v, %v", got, err)
		}
	}
}

func TestNormalizeScopesCap(t *testing.T) {
	if got, err := scopes.Normalize(refs(kb.ScopeCustomer, 0, kb.MaxScopes)); err != nil || len(got) != kb.MaxScopes {
		t.Fatalf("100 unique: %d, %v", len(got), err)
	}
	over := refs(kb.ScopeCustomer, 0, kb.MaxScopes+1)
	if _, err := scopes.Normalize(over); err == nil || err.Fields[0].Path != "scopes" || err.Status != 422 {
		t.Fatalf("101 unique: %v", err)
	}
	dup := append(refs(kb.ScopeCustomer, 0, kb.MaxScopes), refs(kb.ScopeCustomer, 0, 1)...)
	if _, err := scopes.Normalize(dup); err == nil {
		t.Fatal("101 raw entries must be refused even when one is a duplicate (contract maxItems)")
	}
}

func TestNormalizeScopesRefusesATypeOutsideTheEnum(t *testing.T) {
	for _, typ := range []kb.ScopeType{"", "Customer", "customer_tier", "user"} {
		in := []scopes.Ref{{Type: kb.ScopeCustomer, ID: sid(1)}, {Type: typ, ID: sid(2)}}
		_, err := scopes.Normalize(in)
		if err == nil || err.Status != 422 || err.Fields[0].Path != "scopes[1]" {
			t.Fatalf("type %q: %v", typ, err)
		}
	}
	if _, err := scopes.Normalize([]scopes.Ref{{Type: kb.ScopeCustomer}}); err == nil {
		t.Fatal("a nil uuid must be refused")
	}
}

func TestScopeUnknownNamesOnlyTheIndex(t *testing.T) {
	e := kb.ScopeUnknown(3)
	if e.Status != 422 || e.MessageKey != kb.KeyScopeUnknown || len(e.Fields) != 1 || e.Fields[0].Path != "scopes[3]" || e.Fields[0].Code != kb.CodeScopeUnknown {
		t.Fatalf("%+v", e)
	}
	if m := strings.ToLower(e.Fields[0].Message + e.Message); strings.ContainsAny(m, "0123456789") || strings.Contains(m, "delet") || strings.Contains(m, "archiv") || strings.Contains(m, "merge") || strings.Contains(m, "workspace") {
		t.Fatalf("the message tells too much: %q", m)
	}
}
