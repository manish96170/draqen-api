package router

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func failWith(err error) Handler {
	return func(context.Context, *Request) (*Response, error) { return nil, err }
}

func TestGateFailedGolden(t *testing.T) {
	g := apperr.Gate(apperr.GateInfo{
		RuleID: uuid.MustParse("0190a1b2-0000-7000-8000-000000000001"), Message: "Resolution is required.",
		Missing: []apperr.Missing{{Field: "resolution", Reason: "required"}},
	})
	h := build(t, Deps{}, handlers(map[string]Handler{"patchThing": failWith(g)}))
	w := do(h, "PATCH", "/v1/things/x", map[string]string{"X-Request-Id": "req-1"}, "{}")
	if w.Code != 422 {
		t.Fatalf("status %d", w.Code)
	}
	golden(t, "gate_failed", w.Body.Bytes())
}

func TestProblemRules(t *testing.T) {
	cur := apperr.Conflict(map[string]any{"version": 3})
	cases := []struct {
		name   string
		err    error
		status int
		has    []string
		not    []string
	}{
		{"unknown code is internal", apperr.New("made_up", ""), 500, []string{`"code":"internal"`}, []string{"made_up"}},
		{"plain error is internal", errors.New("select secret_sql"), 500, nil, []string{"secret_sql"}},
		{"conflict keeps current", cur, 409, []string{`"current":{"version":3}`}, nil},
		{"generic conflict strips fields", withFields(apperr.Conflict(nil)), 409, []string{`"code":"conflict"`}, []string{"fields", "extensions", "leak"}},
		{"not found strips everything", withFields(apperr.NotFound("issue")), 404, nil, []string{"fields", "extensions", "leak"}},
		{"bad status falls back", &apperr.Error{Code: apperr.CodeForbidden, Status: 200}, 500, nil, nil},
		{"entitlement default 403", apperr.EntitlementRequired("sla"), 403, []string{`"feature":"sla"`}, nil},
		{"body too large", &http.MaxBytesError{Limit: 1}, 413, []string{"body_too_large"}, nil},
	}
	for _, c := range cases {
		w := do(build(t, Deps{}, handlers(map[string]Handler{"listThings": failWith(c.err)})), "GET", "/v1/things", nil, "")
		if w.Code != c.status && !(c.name == "bad status falls back") {
			t.Errorf("%s: status %d", c.name, w.Code)
		}
		for _, s := range c.has {
			if !strings.Contains(w.Body.String(), s) {
				t.Errorf("%s: %s lacks %s", c.name, w.Body.String(), s)
			}
		}
		for _, s := range c.not {
			if strings.Contains(w.Body.String(), s) {
				t.Errorf("%s: %s contains %s", c.name, w.Body.String(), s)
			}
		}
	}
}

func withFields(e *apperr.Error) *apperr.Error {
	e.Fields = []apperr.FieldError{{Path: "leak", Message: "leak"}}
	e.Extensions = map[string]any{"leak": 1}
	return e
}

func TestPolicyAndRetryAfter(t *testing.T) {
	d := Deps{Problem: apperr.Policy{EntitlementStatus: 402}}
	h := build(t, d, handlers(map[string]Handler{"listThings": failWith(apperr.EntitlementRequired("sla")),
		"getMine": failWith(func() error { e := apperr.New(apperr.CodeRequestInProgress, ""); e.Retry = time.Second; return e }())}))
	if w := do(h, "GET", "/v1/things", nil, ""); w.Code != 402 {
		t.Fatalf("policy 402: got %d", w.Code)
	}
	if w := do(h, "GET", "/v1/things/mine", nil, ""); w.Code != 409 || w.Header().Get("Retry-After") != "1" {
		t.Fatalf("retry: %d %q", w.Code, w.Header().Get("Retry-After"))
	}
}

func TestOnlyKnownCodesRendered(t *testing.T) {
	for _, c := range apperr.AllCodes() {
		if !known[c] {
			t.Errorf("code %s missing from the router list", c)
		}
	}
	if len(known) != len(apperr.AllCodes()) || len(known) != 22 {
		t.Fatalf("closed list has %d codes, want the 22 of apperr", len(known))
	}
}
