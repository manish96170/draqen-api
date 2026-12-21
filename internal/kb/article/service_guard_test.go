package article

import (
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestGuardErrorMapsTheArticleTriggerTo422(t *testing.T) {
	err := guardError(&pgconn.PgError{Code: "23514", ConstraintName: "ck_kb_articles_published_audience", Detail: "article=public category=customers"})
	want := AudienceExceedsCategory("public", "customers")
	if err.Error() != want.Error() {
		t.Fatalf("got %v, want %v", err, want)
	}
	other := &pgconn.PgError{Code: "23514", ConstraintName: "other"}
	if guardError(other) != error(other) || guardError(nil) != nil {
		t.Fatal("foreign errors must pass through")
	}
}
