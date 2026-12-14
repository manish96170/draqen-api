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
	mk := func(before, after map[string]json.RawMessage, changed []string, create bool) *gates.Change {
		ch := &gates.Change{Workspace: ws, TeamID: team, IssueTypeID: typ, From: &from, To: from, Create: create, After: after, Changed: changed}
		if before != nil {
			ch.Before = before
		}
		return ch
	}
	with := func(v string) map[string]json.RawMessage {
		if v == "" {
			return state(base...)
		}
		return state(append(append([]string{}, base...), "custom:alw", v)...)
	}
	none, alw := []string{}, []string{"custom:alw"}
	f := []string{"custom:alw"}
	cases := map[string]struct {
		ch   *gates.Change
		want []string
	}{
		"legacy absent, unrelated update passes":  {mk(with(""), with(""), none, false), nil},
		"legacy null, unrelated update passes":    {mk(with("null"), with("null"), none, false), nil},
		"legacy empty string, unrelated passes":   {mk(with(`""`), with(`""`), none, false), nil},
		"explicit empty on absent fails":          {mk(with(""), with(`""`), alw, false), f},
		"explicit null on null fails":             {mk(with("null"), with("null"), alw, false), f},
		"explicit empty on empty string fails":    {mk(with(`""`), with(`""`), alw, false), f},
		"clearing a non-empty value fails":        {mk(with(`"x"`), with(`""`), alw, false), f},
		"clear without Changed but was set fails": {mk(with(`"x"`), with(""), none, false), f},
		"placeholder Before without Changed":      {mk(with(""), with(""), nil, false), f},
		"nil Before is strict":                    {mk(nil, with(""), none, false), f},
		"create still enforces":                   {mk(nil, with(""), nil, true), []string{"custom:onc", "custom:alw"}},
	}
	for name, c := range cases {
		got, err := r.Missing(bg, nil, c.ch)
		if err != nil || !sameSet(fieldsOf(got), c.want) {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	// on_transition is unchanged by Before: entering a matching status still requires the value.
	to := done
	tr := mk(with(""), with(""), none, false)
	tr.To = to
	if got, _ := r.Missing(bg, nil, tr); !sameSet(fieldsOf(got), []string{"custom:trn", "custom:sid"}) {
		t.Errorf("transition: %v", got)
	}
}

// Raw payload spellings in Changed match the field through the canonical helper.
func TestAdapterChangedAliases(t *testing.T) {
	r := fieldcfg.Requirements{Service: reqSvc()}
	from := uuid.New()
	base := []string{"builtin:title", `"t"`, "builtin:status", `"s"`, "builtin:issue_type", `"i"`}
	for _, key := range []string{"custom.alw", "custom:alw", "custom_fields.alw"} {
		ch := &gates.Change{Workspace: ws, TeamID: team, IssueTypeID: typ, From: &from, To: from, Before: state(base...), After: state(base...), Changed: []string{key}}
		got, err := r.Missing(bg, nil, ch)
		if err != nil || !sameSet(fieldsOf(got), []string{"custom:alw"}) {
			t.Errorf("%s: %v %v", key, got, err)
		}
	}
	ch := &gates.Change{Workspace: ws, TeamID: team, IssueTypeID: typ, From: &from, To: from, Before: state(base...), After: state(base...), Changed: []string{"expected_version"}}
	if got, _ := r.Missing(bg, nil, ch); len(got) != 0 {
		t.Errorf("non-field key must not count: %v", got)
	}
}
