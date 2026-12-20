//go:build dbtest

package article_test

import (
	"context"
	"sort"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func (f *fixture) storeTitles(t *testing.T, actor reqctx.Actor) []string {
	t.Helper()
	v := visibility.FromActor(actor, nil, actor.MemberType == "internal", []string{"en"})
	if actor.CustomerID != uuid.Nil {
		tier := uid("t1/" + f.ws.String())
		if actor.CustomerID == uid("c3/"+f.ws.String()) {
			tier = uid("t2/" + f.ws.String())
		} else if actor.CustomerID == uid("c2/"+f.ws.String()) {
			tier = uuid.Nil
		}
		if tier != uuid.Nil {
			v.TierID = &tier
		}
	}
	var out []string
	err := f.r.h.WithTx(f.r.ctx, db.TxOptions{Workspace: actor.WorkspaceID, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		rows, _, err := article.PgStore{}.List(ctx, tx, actor.WorkspaceID, v, false, article.ListSpec{Order: article.Order{Name: "title", Expr: "a.title", Cast: "text"}, Limit: 200})
		for _, r := range rows {
			out = append(out, r.Title)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}
