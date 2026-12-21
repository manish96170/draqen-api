package category

import (
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestGuardErrorMapsTheCategoryTriggerTo422(t *testing.T) {
	err := guardError(&pgconn.PgError{Code: "23514", ConstraintName: "ck_kb_categories_published_audience", Detail: "count=3"})
	if want := AudienceNarrower(3); err.Error() != want.Error() {
		t.Fatalf("got %v, want %v", err, want)
	}
	other := &pgconn.PgError{Code: "23514", ConstraintName: "other"}
	if guardError(other) != error(other) || guardError(nil) != nil {
		t.Fatal("foreign errors must pass through")
	}
}
