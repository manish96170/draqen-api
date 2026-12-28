package article

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

type execQ struct {
	db.Querier
	tag  string
	sql  string
	args []any
}

func (q *execQ) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	q.sql, q.args = sql, args
	return pgconn.NewCommandTag(q.tag), nil
}

func TestInsertRestoredNamesTheArticleAndNeedsOneRow(t *testing.T) {
	art := uuid.New()
	ok := &execQ{tag: "INSERT 0 1"}
	if err := (PgStore{}).InsertRestored(context.Background(), ok, uuid.New(), art, uuid.New(), uuid.New(), nil, nil, kb.AudienceInternal, Body{}); err != nil {
		t.Fatal(err)
	}
	if ok.args[len(ok.args)-1] != art {
		t.Errorf("the last argument must be the article id: %v", ok.args)
	}
	none := &execQ{tag: "INSERT 0 0"}
	err := (PgStore{}).InsertRestored(context.Background(), none, uuid.New(), art, uuid.New(), uuid.New(), nil, nil, kb.AudienceInternal, Body{})
	if got := statusOf(t, err); got != 404 {
		t.Fatalf("a source row that is not of the article: status %d (%v), want 404", got, err)
	}
}
