//go:build dbtest

package scopes_test

import (
	"context"
	"encoding/json"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/scopes"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func ref(t kb.ScopeType, id uuid.UUID) scopes.Ref { return scopes.Ref{Type: t, ID: id} }

func (w *world) validate(t *testing.T, ws uuid.UUID, want []scopes.Ref, existing []kb.Scope) string {
	t.Helper()
	var body string
	err := w.app(t, ws, func(ctx context.Context, q db.Querier) error {
		if e := scopes.ValidateRefs(ctx, q, ws, want, existing); e != nil {
			b, _ := json.Marshal(e.Fields)
			body = string(b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestValidateRefsAnswersOneGenericBodyForEveryBadId(t *testing.T) {
	w := newWorld(t, "val")
	ws := w.a
	good := []scopes.Ref{ref(kb.ScopeCustomer, w.id(ws, "cust")), ref(kb.ScopeTier, w.id(ws, "tier"))}
	if body := w.validate(t, ws, good, nil); body != "" {
		t.Fatalf("good list refused: %s", body)
	}
	bad := map[string]scopes.Ref{
		"other workspace":  ref(kb.ScopeCustomer, w.id(w.b, "cust")),
		"unknown":          ref(kb.ScopeCustomer, uuid.New()),
		"deleted":          ref(kb.ScopeCustomer, w.id(ws, "gone")),
		"merged away":      ref(kb.ScopeCustomer, w.id(ws, "merged")),
		"archived tier":    ref(kb.ScopeTier, w.id(ws, "arch")),
		"tier of other ws": ref(kb.ScopeTier, w.id(w.b, "tier")),
		"wrong type":       ref(kb.ScopeCustomer, w.id(ws, "tier")),
	}
	var first string
	for name, b := range bad {
		body := w.validate(t, ws, append([]scopes.Ref{good[0]}, b), nil)
		if body == "" {
			t.Fatalf("%s accepted", name)
		}
		if first == "" {
			first = body
		}
		if body != first {
			t.Fatalf("%s answers a different body:\n%s\n%s", name, body, first)
		}
	}
}

func TestValidateRefsSkipsEntriesAlreadyStored(t *testing.T) {
	w := newWorld(t, "stored")
	ws := w.a
	arch := ref(kb.ScopeTier, w.id(ws, "arch"))
	existing := []kb.Scope{{ScopeType: kb.ScopeTier, ScopeID: arch.ID}}
	if body := w.validate(t, ws, []scopes.Ref{arch}, existing); body != "" {
		t.Fatalf("an unchanged archived tier is refused: %s", body)
	}
	if body := w.validate(t, ws, []scopes.Ref{ref(kb.ScopeCustomer, w.id(ws, "gone")), arch}, existing); body == "" {
		t.Fatal("a new deleted customer was accepted next to a stored archived tier")
	}
}

func TestApplyDiffsAndKeepsUnchangedRows(t *testing.T) {
	w := newWorld(t, "apply")
	ws, art := w.a, w.id(w.a, "art")
	var seq atomic.Int64
	newID := func() uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte{byte(seq.Add(1))}) }
	run := func(want []scopes.Ref) (added, removed int, rows []kb.Scope) {
		err := w.app(t, ws, func(ctx context.Context, q db.Querier) (err error) {
			if added, removed, err = scopes.Apply(ctx, q, ws, kb.TargetArticle, art, want, newID); err != nil {
				return err
			}
			rows, err = scopes.List(ctx, q, ws, kb.TargetArticle, art)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	c, tier := ref(kb.ScopeCustomer, w.id(ws, "cust")), ref(kb.ScopeTier, w.id(ws, "tier"))
	if a, r, rows := run([]scopes.Ref{c, tier}); a != 2 || r != 0 || len(rows) != 2 {
		t.Fatalf("first apply: %d %d %v", a, r, rows)
	}
	_, _, before := run([]scopes.Ref{c, tier})
	a, r, after := run([]scopes.Ref{c, tier})
	if a != 0 || r != 0 || !reflect.DeepEqual(before, after) {
		t.Fatalf("a repeat must write nothing: %d %d", a, r)
	}
	a, r, rows := run([]scopes.Ref{c})
	if a != 0 || r != 1 || len(rows) != 1 || rows[0].ScopeType != kb.ScopeCustomer || rows[0].ID != before[0].ID {
		t.Fatalf("drop the tier: %d %d %v (before %v)", a, r, rows, before)
	}
	if a, r, rows := run(nil); a != 0 || r != 1 || len(rows) != 0 {
		t.Fatalf("clear: %d %d %v", a, r, rows)
	}
	if rows := w.listOther(t, w.b, art); len(rows) != 0 {
		t.Fatalf("another workspace sees %v", rows)
	}
}

func (w *world) listOther(t *testing.T, ws, target uuid.UUID) (rows []kb.Scope) {
	t.Helper()
	if err := w.app(t, ws, func(ctx context.Context, q db.Querier) (err error) {
		rows, err = scopes.List(ctx, q, ws, kb.TargetArticle, target)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return rows
}
