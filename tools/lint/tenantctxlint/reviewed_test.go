package main

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

const regSrc = "package apperr\n\nvar constraints = map[string]string{}\n\nfunc RegisterConstraint(a, b string) { constraints[a] = b }\n"

func reg(extra string) map[string]string {
	return map[string]string{"internal/platform/apperr/wrap.go": regSrc, "internal/platform/apperr/use.go": extra}
}

func TestReviewedStartupRowStaysOnlyWithoutCallers(t *testing.T) {
	if out, err := scan(t, reg("package apperr\n")); err != nil || len(out) != 0 {
		t.Fatalf("no caller: the reviewed row must hold: %q %v", out, err)
	}
	runtime := "package apperr\n\nfunc ReviewRuntimeCaller() { RegisterConstraint(\"a\", \"b\") }\n"
	if _, err := scan(t, reg(runtime)); err == nil || !strings.Contains(err.Error(), "stale row") {
		t.Fatalf("a runtime caller must fail the lint as a stale row: %v", err)
	}
	init := "package apperr\n\nfunc init() { RegisterConstraint(\"a\", \"b\") }\n"
	if _, err := scan(t, reg(init)); err == nil || !strings.Contains(err.Error(), "stale row") {
		t.Fatalf("an init caller makes the row redundant and must fail as stale: %v", err)
	}
	asValue := "package apperr\n\nvar f = RegisterConstraint\n"
	if _, err := scan(t, reg(asValue)); err == nil {
		t.Fatal("use as a value must fail")
	}
}

func TestReviewedStartupFunctionGone(t *testing.T) {
	files := reg("package apperr\n")
	files["internal/platform/apperr/wrap.go"] = "package apperr\n\nfunc Other() {}\n"
	if _, err := scan(t, files); err == nil || !strings.Contains(err.Error(), "no such top-level function") {
		t.Fatalf("a row without its function must fail: %v", err)
	}
}

func TestReviewedStartupExpiredRowFailsLint(t *testing.T) {
	const key = "internal/platform/apperr.RegisterConstraint"
	old := typedkit.ReviewedStartup[key]
	defer func() { typedkit.ReviewedStartup[key] = old }()
	typedkit.ReviewedStartup[key] = typedkit.Reviewed{Reason: old.Reason, Owner: old.Owner, Expires: "2020-01-01"}
	if _, err := scan(t, reg("package apperr\n")); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("an expired row must fail the lint itself: %v", err)
	}
}
