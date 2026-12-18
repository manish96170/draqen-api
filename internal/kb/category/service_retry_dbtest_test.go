//go:build dbtest

package category_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/category"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// staleStore reports no taken path, as a reader that missed a concurrent commit would; the unique index then refuses the insert.
type staleStore struct {
	category.PgStore
	probes int
}

func (s *staleStore) PathsAmong(context.Context, db.Querier, uuid.UUID, string, []string, uuid.UUID) (map[string]bool, error) {
	s.probes++
	return map[string]bool{}, nil
}

func TestUniqueIndexIsTheSafetyNetAndFailsWithSlugTaken(t *testing.T) {
	ws := wsID("safety")
	r := newRig(t, ws)
	r.create(t, ws, "Guides", nil)
	st := &staleStore{}
	svc, err := category.New(r.h, r.auth, st, func() uuid.UUID { return uuid.New() })
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Create(r.ctx, actor(ws), category.CreateInput{Name: "Guides"})
	if code(err) != "slug_taken" {
		t.Fatalf("a refused insert must end in SlugTaken: %v", err)
	}
	if st.probes != category.MaxPathRetries+1 {
		t.Fatalf("planned %d times, want %d", st.probes, category.MaxPathRetries+1)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_categories WHERE workspace_id = $1`, ws); n != 1 {
		t.Fatalf("rows = %d, the failed create left a row", n)
	}
}
