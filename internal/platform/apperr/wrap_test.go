package apperr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestWrapSQLState(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		code   Code
		status int
		retry  time.Duration
	}{
		{"nil", nil, "", 0, 0},
		{"unique", &pgconn.PgError{Code: "23505", ConstraintName: "issues_key_uq"}, CodeConflict, 409, 0},
		{"fk", &pgconn.PgError{Code: "23503"}, CodeValidationFailed, 422, 0},
		{"check", &pgconn.PgError{Code: "23514"}, CodeValidationFailed, 422, 0},
		{"serialization", &pgconn.PgError{Code: "40001"}, CodeServiceUnavailable, 503, time.Second},
		{"deadlock", &pgconn.PgError{Code: "40P01"}, CodeServiceUnavailable, 503, time.Second},
		{"lock timeout", &pgconn.PgError{Code: "55P03"}, CodeServiceUnavailable, 503, time.Second},
		{"statement timeout", &pgconn.PgError{Code: "57014"}, CodeServiceUnavailable, 503, 0},
		{"rls", &pgconn.PgError{Code: "42501"}, CodeInternal, 500, 0},
		{"unknown sqlstate", &pgconn.PgError{Code: "XX000"}, CodeInternal, 500, 0},
		{"wrapped pg", fmt.Errorf("insert: %w", &pgconn.PgError{Code: "23505"}), CodeConflict, 409, 0},
		{"deadline", context.DeadlineExceeded, CodeServiceUnavailable, 503, 0},
		{"canceled", fmt.Errorf("x: %w", context.Canceled), CodeServiceUnavailable, 503, 0},
		{"plain", errors.New("boom"), CodeInternal, 500, 0},
	}
	for _, c := range cases {
		got := Wrap(c.err)
		if c.err == nil {
			if got != nil {
				t.Errorf("%s: want nil", c.name)
			}
			continue
		}
		if got.Code != c.code || got.Status != c.status || got.Retry != c.retry || !errors.Is(got, c.err) {
			t.Errorf("%s: got %+v", c.name, got)
		}
	}
}

func TestWrapDetails(t *testing.T) {
	RegisterConstraint("issues_key_uq", "issues_key_uq")
	if e := Wrap(&pgconn.PgError{Code: "23505", ConstraintName: "issues_key_uq"}); e.Extensions["constraint"] != "issues_key_uq" {
		t.Fatal("registered constraint name must be kept")
	}
	if e := Wrap(&pgconn.PgError{Code: "23505", ConstraintName: `x"; DROP`}); e.Extensions != nil {
		t.Fatal("unsafe constraint name must be dropped")
	}
	if e := Wrap(&pgconn.PgError{Code: "42501", Message: "secret"}); e.Params["alarm"] != "rls_violation" {
		t.Fatal("42501 needs the rls_violation alarm")
	}
	_, body := Problem(Wrap(&pgconn.PgError{Code: "42501", Message: "secret"}), "r", "")
	if bytes.Contains(body, []byte("secret")) || bytes.Contains(body, []byte("rls")) {
		t.Fatalf("42501 detail leaked: %s", body)
	}
	own := NotFound("issue")
	if Wrap(fmt.Errorf("x: %w", own)) != own {
		t.Fatal("*Error must pass through")
	}
}
