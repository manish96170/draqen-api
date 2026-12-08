package registry_test

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/rules/registry"
)

func spec() registry.Spec { return registry.DefaultSpec() }

func TestBuildRefusals(t *testing.T) {
	cases := map[string]struct {
		edit func(*registry.Spec)
		want string
	}{
		"duplicate trigger":  {func(s *registry.Spec) { s.Triggers = append(s.Triggers, s.Triggers[0]) }, "duplicate trigger"},
		"bad trigger id":     {func(s *registry.Spec) { s.Triggers[0].ID = "Issue-Created" }, "malformed"},
		"no events":          {func(s *registry.Spec) { s.Triggers[0].Events = nil }, "needs a label key"},
		"loops without ent":  {func(s *registry.Spec) { s.Triggers[0].Phase = registry.PhaseLoops }, "needs entitlement loops"},
		"unknown ns in trig": {func(s *registry.Spec) { s.Triggers[0].Namespaces = []string{"bogus.x"} }, "unknown namespace"},
		"duplicate filter key": {func(s *registry.Spec) {
			s.Triggers[0].Filters = append(s.Triggers[0].Filters, s.Triggers[0].Filters[0])
		}, "duplicate filter"},
		"duplicate action":    {func(s *registry.Spec) { s.Actions = append(s.Actions, s.Actions[0]) }, "duplicate action"},
		"bad action kind":     {func(s *registry.Spec) { s.Actions[0].Kind = "x" }, "kind rule or loop"},
		"bad action id":       {func(s *registry.Spec) { s.Actions[0].ID = "Bad Id" }, "malformed"},
		"duplicate namespace": {func(s *registry.Spec) { s.Namespaces = append(s.Namespaces, s.Namespaces[0]) }, "duplicate namespace"},
		"non-whitelisted ns":  {func(s *registry.Spec) { s.Namespaces[0].Name = "secrets" }, "not a smart-value root"},
		"leaf outside ns":     {func(s *registry.Spec) { s.Namespaces[0].Leaves[0].Path = "actor.id" }, "outside namespace"},
		"duplicate leaf": {func(s *registry.Spec) {
			s.Namespaces[0].Leaves = append(s.Namespaces[0].Leaves, s.Namespaces[0].Leaves[0])
		}, "duplicate leaf"},
		"bad leaf type":    {func(s *registry.Spec) { s.Namespaces[0].Leaves[0].Type = "blob" }, "unknown type"},
		"bad leaf taint":   {func(s *registry.Spec) { s.Namespaces[0].Leaves[0].Taint = 9 }, "unknown taint"},
		"rest not last":    {func(s *registry.Spec) { s.Namespaces[0].Leaves[0].Path = "issue.**.id" }, "must be last"},
		"bad leaf path":    {func(s *registry.Spec) { s.Namespaces[0].Leaves[0].Path = "issue..id" }, "bad path"},
		"bad segment":      {func(s *registry.Spec) { s.Namespaces[0].Leaves[0].Path = "issue.a[1]" }, "bad segment"},
		"empty namespace":  {func(s *registry.Spec) { s.Namespaces[0].Leaves = nil }, "no leaves"},
		"duplicate filter": {func(s *registry.Spec) { s.Filters = append(s.Filters, s.Filters[0]) }, "filter"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := spec()
			c.edit(&s)
			_, err := registry.Build(s)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestBuildReportsEveryProblem(t *testing.T) {
	s := spec()
	s.Triggers = append(s.Triggers, s.Triggers[0])
	s.Actions = append(s.Actions, s.Actions[0])
	_, err := registry.Build(s)
	if err == nil || !strings.Contains(err.Error(), "duplicate trigger") || !strings.Contains(err.Error(), "duplicate action") {
		t.Fatalf("err = %v", err)
	}
}

func TestBuildCopiesItsInput(t *testing.T) {
	s := spec()
	r, err := registry.Build(s)
	if err != nil {
		t.Fatal(err)
	}
	s.Triggers[0].Events[0], s.Actions[0].ID, s.Filters[0] = "x", "x", "x"
	s.Namespaces[0].Leaves[0].Path = "x"
	if r.Triggers()[0].Events[0] != "issue.created" || r.Actions()[0].ID != "issue.set_fields" || r.Filters()[0] != "default" || r.Namespaces()[0].Leaves[0].Path != "issue.id" {
		t.Fatal("Build kept a reference to its input")
	}
}

func TestLoopsPhaseEntriesRegisterWithEntitlement(t *testing.T) {
	s := spec()
	s.Actions = append(s.Actions, registry.ActionSpec{ID: "agent.run", LabelKey: "rules.action.agent.run", Phase: registry.PhaseLoops, Kind: "loop", Entitlement: "loops"})
	r, err := registry.Build(s)
	if err != nil {
		t.Fatal(err)
	}
	if a, ok := r.Action("agent.run"); !ok || a.Kind != "loop" {
		t.Fatalf("agent.run = %+v %v", a, ok)
	}
	if _, ok := r.Action("missing"); ok {
		t.Fatal("unknown action found")
	}
	if _, ok := r.Trigger("missing"); ok {
		t.Fatal("unknown trigger found")
	}
	if tr, ok := r.Trigger("schedule"); !ok || tr.ID != "schedule" {
		t.Fatal("schedule not found")
	}
	if !r.TemplatesOnly("param") || r.TemplatesOnly("issue") || r.TemplatesOnly("nope") {
		t.Fatal("TemplatesOnly")
	}
}

func TestLeafJSONRejectsUnknownTaint(t *testing.T) {
	var l registry.Leaf
	if err := l.UnmarshalJSON([]byte(`{"path":"a","type":"string","taint":"x"}`)); err == nil {
		t.Fatal("unknown taint accepted")
	}
	if err := l.UnmarshalJSON([]byte(`[`)); err == nil {
		t.Fatal("bad json accepted")
	}
}
