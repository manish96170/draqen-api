package fieldcfg_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/gates"
)

// Adapter-level: gates.Change.Before decides whether an always field was cleared by this write.
func TestRequirementsAdapterLegacyEmpty(t *testing.T) {
	r := fieldcfg.Requirements{Service: reqSvc()}
	base := []string{"builtin:title", `"t"`, "builtin:status", `"s"`, "builtin:issue_type", `"i"`}
	from := uuid.New()
	mk := func(before, after map[string]json.RawMessage, create bool) *gates.Change {
		ch := &gates.Change{Workspace: ws, TeamID: team, IssueTypeID: typ, From: &from, To: from, Create: create, After: after}
		if before != nil {
			ch.Before = before
		}
		return ch
	}
	legacy := state(base...)
	set := state(append(append([]string{}, base...), "custom:alw", `"x"`)...)
	cleared := state(append(append([]string{}, base...), "custom:alw", `""`)...)
	cases := map[string]struct {
		ch   *gates.Change
		want []string
	}{
		"unrelated update of a legacy empty field passes": {mk(legacy, legacy, false), nil},
		"patch clearing the field fails":                  {mk(set, cleared, false), []string{"custom:alw"}},
		"patch clearing to null fails":                    {mk(set, legacy, false), []string{"custom:alw"}},
		"patch explicitly setting empty on legacy fails":  {mk(legacy, cleared, false), []string{"custom:alw"}},
		"unknown Before stays strict":                     {mk(nil, legacy, false), []string{"custom:alw"}},
		"create still enforces":                           {mk(nil, legacy, true), []string{"custom:onc", "custom:alw"}},
	}
	for name, c := range cases {
		got, err := r.Missing(bg, nil, c.ch)
		if err != nil || !sameSet(fieldsOf(got), c.want) {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	// on_transition is unchanged by Before: entering a matching status still requires the value.
	to := done
	tr := mk(legacy, legacy, false)
	tr.To = to
	if got, _ := r.Missing(bg, nil, tr); !sameSet(fieldsOf(got), []string{"custom:trn", "custom:sid"}) {
		t.Errorf("transition: %v", got)
	}
}
