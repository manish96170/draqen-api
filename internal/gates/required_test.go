package gates_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
)

const rfCfg = `{"fields":[{"field":"builtin:resolution"},{"field":"custom:notes"}],"allow_exempt":true}`

// F06-RULE-17: empty values are missing, in config order; allow_exempt is ignored; applies on create and transition.
func TestRule17RequiredFields(t *testing.T) {
	cases := map[string]struct {
		cfg  string
		set  map[string]string
		want []string
	}{
		"both set":             {rfCfg, map[string]string{"builtin:resolution": "fixed", "custom:notes": "n"}, nil},
		"one empty":            {rfCfg, map[string]string{"builtin:resolution": "fixed"}, []string{"custom:notes"}},
		"both empty in order":  {rfCfg, nil, []string{"builtin:resolution", "custom:notes"}},
		"allow_exempt ignored": {`{"fields":[{"field":"a"}],"allow_exempt":true}`, nil, []string{"a"}},
		"invalid config":       {`{"fields":[]}`, nil, []string{"config"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ch := change()
			f := evalOne(t, gates.Deps{Values: fakeValues{tc.set}}, ch, "required_fields", tc.cfg)
			var got []string
			for _, m := range f.Missing {
				got = append(got, m.Field)
				if m.Reason != gates.ReasonRequired && m.Reason != gates.ReasonInvalid {
					t.Fatalf("reason %q", m.Reason)
				}
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("got %v want %v", got, tc.want)
				}
			}
		})
	}
}

func TestRule17AppliesOnCreateAndFailsClosedWithoutReader(t *testing.T) {
	ch := change()
	ch.Create, ch.From = true, nil
	s := evaluator(fakeLoader{wild: edge(gate("r", "required_fields", rfCfg, 0))}, fakePolicy{}, gates.Deps{Values: fakeValues{}})
	if out, err := s.Evaluate(bg, nil, ch); err != nil || len(out.Failures) != 1 {
		t.Fatalf("create: %+v %v", out, err)
	}
	s = evaluator(fakeLoader{exact: edge(gate("r", "required_fields", rfCfg, 0))}, fakePolicy{}, gates.Deps{})
	if _, err := s.Evaluate(bg, nil, change()); err == nil {
		t.Fatal("no value reader must error, never pass")
	}
	s = evaluator(fakeLoader{exact: edge(gate("r", "required_fields", `{"fields":[{"field":"unknown"}]}`, 0))}, fakePolicy{}, gates.Deps{Values: fakeValues{}})
	if _, err := s.Evaluate(bg, nil, change()); err == nil {
		t.Fatal("unknown field must error")
	}
}

// F06-RULE-21: requirements join the gate failures; fields already reported by a gate are not repeated; the pseudo gate has the zero id and
// goes after the real gates; with no gate failure the pseudo gate stands alone.
func TestRule21RequirementUnion(t *testing.T) {
	m := func(f string) gates.Missing { return gates.Missing{Field: f, Reason: gates.ReasonRequired} }
	cases := map[string]struct {
		gates   []gates.Gate
		miss    []gates.Missing
		wantIDs []uuid.UUID
		pseudo  []string
	}{
		"requirement only":      {nil, []gates.Missing{m("a"), m("b")}, []uuid.UUID{uuid.Nil}, []string{"a", "b"}},
		"gate only":             {[]gates.Gate{gate("rf", "required_fields", `{"fields":[{"field":"a"}]}`, 0)}, nil, []uuid.UUID{id("rf")}, nil},
		"dedupe by field":       {[]gates.Gate{gate("rf", "required_fields", `{"fields":[{"field":"a"}]}`, 0)}, []gates.Missing{m("a"), m("b")}, []uuid.UUID{id("rf"), uuid.Nil}, []string{"b"}},
		"all deduped":           {[]gates.Gate{gate("rf", "required_fields", `{"fields":[{"field":"a"}]}`, 0)}, []gates.Missing{m("a")}, []uuid.UUID{id("rf")}, nil},
		"duplicates in missing": {nil, []gates.Missing{m("a"), m("a")}, []uuid.UUID{uuid.Nil}, []string{"a"}},
		"neither":               {nil, nil, nil, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := evaluator(fakeLoader{exact: edge(tc.gates...)}, fakePolicy{}, gates.Deps{Values: fakeValues{}}).WithRequirements(fakeReqs{tc.miss})
			out, err := s.Evaluate(bg, nil, change())
			if err != nil {
				t.Fatal(err)
			}
			got := ids(out.Failures)
			if len(got) != len(tc.wantIDs) {
				t.Fatalf("ids %v want %v", got, tc.wantIDs)
			}
			for i := range got {
				if got[i] != tc.wantIDs[i] {
					t.Fatalf("ids %v want %v", got, tc.wantIDs)
				}
			}
			if out.RequirementFailed != (tc.pseudo != nil) {
				t.Fatalf("RequirementFailed %v", out.RequirementFailed)
			}
			if tc.pseudo != nil {
				p := out.Failures[len(out.Failures)-1]
				if p.GateType != gates.RequirementGateType || len(p.Missing) != len(tc.pseudo) {
					t.Fatalf("%+v", p)
				}
			}
		})
	}
}

// RULE-23 over the pseudo gate: an override passes requirement failures too (not ACL, decided before).
func TestRule21RequirementOverridable(t *testing.T) {
	s := evaluator(fakeLoader{}, fakePolicy{override: true}, gates.Deps{}).WithRequirements(fakeReqs{[]gates.Missing{{Field: "a", Reason: "required"}}})
	ch := change()
	ch.Override = &gates.Override{Reason: "ok"}
	out, err := s.Evaluate(bg, nil, ch)
	if err != nil || len(out.Failures) != 0 || len(out.Overridden) != 1 || out.Overridden[0] != uuid.Nil {
		t.Fatalf("%+v %v", out, err)
	}
}
