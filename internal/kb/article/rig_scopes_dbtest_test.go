//go:build dbtest

package article_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/kb/scopes"
)

func cust(ws uuid.UUID, n string) scopes.Ref {
	return scopes.Ref{Type: kb.ScopeCustomer, ID: uid("c" + n + "/" + ws.String())}
}

func tier(ws uuid.UUID, n string) scopes.Ref {
	return scopes.Ref{Type: kb.ScopeTier, ID: uid("t" + n + "/" + ws.String())}
}

// scoped is a draft article of audience customers.
func (r *rig) scoped(t *testing.T, ws uuid.UUID, title string) article.Article {
	t.Helper()
	return r.ready(t, ws, title, kb.AudienceCustomers, nil)
}

func (r *rig) setScopes(ws uuid.UUID, a article.Article, refs ...scopes.Ref) (article.Article, error) {
	return r.svc.SetScopes(r.ctx, internal(ws), article.ScopesInput{ID: a.ID, ExpectedVersion: a.Version, Scopes: refs})
}

func (r *rig) mustScopes(t *testing.T, ws uuid.UUID, a article.Article, refs ...scopes.Ref) article.Article {
	t.Helper()
	out, err := r.setScopes(ws, a, refs...)
	if err != nil {
		t.Fatalf("set scopes: %v", err)
	}
	return out
}

func (r *rig) rows(t *testing.T, ws, id uuid.UUID) int {
	t.Helper()
	return r.count(t, ws, `SELECT count(*) FROM kb_audience_scopes WHERE target_id = $1`, id)
}

func refsOf(r ...scopes.Ref) []scopes.Ref { return r }
