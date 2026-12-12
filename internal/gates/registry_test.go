package gates_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// F06-RULE-27: publish validation codes.
func TestRule27PublishValidation(t *testing.T) {
	reg := gates.Launch(gates.Deps{})
	has := func(k string) bool { return k == "integrations_git" }
	none := func(string) bool { return false }
	cases := map[string]struct {
		typ, cfg string
		ent      func(string) bool
		want     string
	}{
		"ok comment":         {"comment_required", commentCfg, none, ""},
		"ok pr":              {"pr_merged", prCfg, has, ""},
		"unknown type":       {"approval", `{}`, has, gates.CodeUnknownType},
		"trimmed type":       {"required_fields", `{"fields":[]}`, has, gates.CodeUnknownType},
		"bad config":         {"comment_required", `{"visibility":"all"}`, has, gates.CodeConfigInvalid},
		"extra key":          {"comment_required", `{"x":1}`, has, gates.CodeConfigInvalid},
		"not an object":      {"comment_required", `[1]`, has, gates.CodeConfigInvalid},
		"missing entitlment": {"pr_merged", prCfg, none, gates.CodeEntitlementMissed},
		"nil entitlement fn": {"pr_merged", prCfg, nil, gates.CodeEntitlementMissed},
		"config before ent":  {"pr_merged", `{"min_merged_links":0}`, none, gates.CodeConfigInvalid},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := reg.ValidateConfig(tc.typ, []byte(tc.cfg), tc.ent); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

type stubType struct{ key string }

func (s stubType) Key() string                  { return s.key }
func (stubType) SchemaVersion() int             { return 1 }
func (stubType) Validate(json.RawMessage) error { return nil }
func (stubType) RequiresEntitlement() string    { return "" }
func (stubType) ApplicableOn() []string         { return []string{"transition"} }
func (stubType) Evaluate(context.Context, db.Querier, *gates.Change, gates.Gate) (gates.Result, error) {
	return gates.Result{Passed: true}, nil
}

func TestRegistryRejectsDuplicateAndListsLaunchTypes(t *testing.T) {
	if got := strings.Join(gates.Launch(gates.Deps{}).Keys(), ","); got != "comment_required,pr_merged" {
		t.Fatal(got)
	}
	if _, err := gates.NewRegistry(stubType{"a"}, stubType{"a"}); !errors.Is(err, gates.ErrDuplicateType) {
		t.Fatal(err)
	}
	if _, err := gates.NewEvaluator(nil, nil, nil, nil); !errors.Is(err, gates.ErrBadDeps) {
		t.Fatal(err)
	}
}
