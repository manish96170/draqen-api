package apperr

import (
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/authz"
)

func ext(t *testing.T, e *Error) map[string]any {
	t.Helper()
	_, body := Problem(e, "r", "")
	var m struct{ Extensions map[string]any }
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	return m.Extensions
}

func TestForbiddenHidesReasonByDefault(t *testing.T) {
	if _, ok := ext(t, Forbidden(authz.Decision{Reason: "secret_reason"}))["why"]; ok {
		t.Fatal("why leaked without explain permission")
	}
}

func TestForbiddenExplainedOptIn(t *testing.T) {
	if got := ext(t, ForbiddenExplained(authz.Decision{Reason: "explicit_deny"}))["why"]; got != "explicit_deny" {
		t.Fatalf("why = %v", got)
	}
}

func TestConstraintAllowlist(t *testing.T) {
	RegisterConstraint("issues_key_uq", "issue_key")
	cases := map[string]any{"issues_key_uq": "issue_key", "internal_tenant_secret_constraint": nil, "Bad Name;": nil}
	for db, want := range cases {
		e := Wrap(&pgconn.PgError{Code: "23505", ConstraintName: db})
		if got := ext(t, e)["constraint"]; got != want {
			t.Errorf("%q: constraint %v, want %v", db, got, want)
		}
	}
}

func TestCrossCuttingCodes(t *testing.T) {
	for _, c := range []Code{"key_minting_disabled", "account_banned"} {
		if s, _ := Problem(New(c, ""), "r", ""); s != 403 {
			t.Errorf("%s status %d, want 403", c, s)
		}
	}
}
