package views

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

type atomicStore struct {
	Store
	mu           sync.Mutex
	v            View
	restoreLimit int
}

func (s *atomicStore) Get(_ context.Context, _ reqctx.Actor, _ uuid.UUID, _ bool) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.v, nil
}
func (s *atomicStore) Update(_ context.Context, _ db.Tx, _ reqctx.Actor, v View, _ *Version, expected int) (View, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.v.Version != expected {
		return View{}, false, nil
	}
	s.v = v
	return v, true, nil
}
func (s *atomicStore) Restore(_ context.Context, _ db.Tx, _ reqctx.Actor, _ uuid.UUID, limit int) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.restoreLimit = limit
	return s.v, nil
}

func TestUpdateUsesConditionalVersionWrite(t *testing.T) {
	a := testActor()
	st := &atomicStore{v: View{ID: uuid.New(), WorkspaceID: a.WorkspaceID, OwnerID: a.UserID, Entity: filter.EntityIssue, Scope: ScopePersonal, Name: "one", Filter: filter.AST{}, Display: map[string]any{}, Version: 1, LastVersionNo: 1}}
	s, _ := New(&testkit.Authorizer{}, st, uuid.New, testRunner{})
	names := []string{"two", "three"}
	id := st.v.ID
	errs := make(chan error, 2)
	for i := range names {
		go func(i int) {
			_, err := s.Update(context.Background(), a, UpdateInput{ID: id, ExpectedVersion: 1, Name: &names[i]})
			errs <- err
		}(i)
	}
	var ok, stale int
	for range names {
		if err := <-errs; err == nil {
			ok++
		} else {
			stale++
		}
	}
	if ok != 1 || stale != 1 {
		t.Fatalf("ok=%d stale=%d", ok, stale)
	}
}

func TestRestorePassesAtomicScopeLimit(t *testing.T) {
	a := testActor()
	st := &atomicStore{v: View{ID: uuid.New(), WorkspaceID: a.WorkspaceID, OwnerID: a.UserID, Scope: ScopePersonal}}
	s, _ := New(&testkit.Authorizer{}, st, uuid.New, testRunner{})
	if _, err := s.Restore(context.Background(), a, st.v.ID); err != nil {
		t.Fatal(err)
	}
	if st.restoreLimit != MaxPersonal {
		t.Fatalf("limit=%d", st.restoreLimit)
	}
}
