//go:build dbtest

package visibility

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// F00-U66 round 2 (R2-M01) on PostgreSQL: a writing transaction holds an uncommitted private-team membership. Composing for the read-only transaction of the
// context with the querier of the writing one is refused, nothing is cached under the committed pair, and after the rollback the private issue stays hidden.
func TestQuerierOfAnotherTransactionCannotPublishUncommittedTeams(t *testing.T) {
	conn := startPG(t)
	ctx := context.Background()
	u, issue := usr(3), nid(9666)
	must(t, conn, "INSERT INTO teams (id,workspace_id,is_private) VALUES ($1,$2,true)", u16(tm2), u16(wsID))
	must(t, conn, "INSERT INTO issues (id,workspace_id,team_id,status_category) VALUES ($1,$2,$3,'started')", u16(issue), u16(wsID), u16(tm2))
	writer, err := pgx.Connect(ctx, conn.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close(ctx)
	wtx, err := writer.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer wtx.Rollback(ctx)
	if _, err = wtx.Exec(ctx, "INSERT INTO team_members VALUES ($1,$2,$3)", wsID, tm2, u); err != nil {
		t.Fatal(err)
	}
	rtx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer rtx.Rollback(ctx)
	rq, wq := pgTx{rtx}, pgTx{wtx}
	ro := db.WithTxInfo(ctx, db.TxInfo{Workspace: wsID, User: u, Epochs: epA, Q: rq})
	req := issueReq(arche("developer").actor())
	comp, _ := fixComposer(t, newWorld(archetypes()))
	if _, err = comp.Compose(ro, wq, req); !errors.Is(err, ErrQuerierMismatch) {
		t.Fatalf("a querier of another transaction: %v", err)
	}
	if err = wtx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := comp.Compose(ro, rq, req)
	if err != nil {
		t.Fatal(err)
	}
	if visibleIDs(t, rtx, rq, got, "")[issue] {
		t.Fatal("the rolled-back private-team membership is visible")
	}
}
