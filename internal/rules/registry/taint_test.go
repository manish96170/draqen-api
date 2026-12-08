package registry_test

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/rules/registry"
	"github.com/manish96170/draqen-api/internal/rules/smart"
)

func TestTaintOfLeaves(t *testing.T) {
	r := registry.Default()
	cases := []struct {
		path string
		want smart.Taint
		ok   bool
	}{
		{"issue.key", smart.CustomerSafe, true},
		{"issue.status.name", smart.CustomerSafe, true},
		{"issue.labels[0]", smart.CustomerSafe, true},
		{"issue.labels", smart.CustomerSafe, true},
		{"issue.sla.first_response.due_at", smart.CustomerSafe, true},
		{"issue.description_text", smart.Internal, true},
		{"issue.assignee.email", smart.Internal, true},
		{"issue.customer.tier", smart.Internal, true},
		{"issue.customer.name", smart.CustomerSafe, true},
		{"issue.roles.qa.name", smart.Internal, true},
		{"issue.custom.severity", smart.Internal, true},
		{"issue.status", 0, false},
		{"issue.nothing", 0, false},
		{"issue.key.more", 0, false},
		{"trigger.comment.body", smart.Internal, true},
		{"trigger.comment.visibility", smart.CustomerSafe, true},
		{"trigger.from.status.name", smart.CustomerSafe, true},
		{"trigger.from.priority", smart.Internal, true},
		{"trigger.to.custom.x.y", smart.Internal, true},
		{"trigger.webhook.body.a.b[2].c", smart.Internal, true},
		{"trigger.webhook", 0, false},
		{"now", smart.CustomerSafe, true},
		{"now.x", 0, false},
		{"vars.anything.deep", smart.Internal, true},
		{"step.s1.result.issue.key", smart.CustomerSafe, true},
		{"step.s1.result.body.x", smart.Internal, true},
		{"step.s1.result", 0, false},
		{"param.msg", smart.CustomerSafe, true},
		{"rule.name", smart.Internal, true},
		{"rule.chain.depth", smart.CustomerSafe, true},
		{"nosuch.x", 0, false},
	}
	for _, c := range cases {
		tpl, err := smart.Parse("{{ " + c.path + " }}")
		if err != nil {
			t.Fatalf("%s: %v", c.path, err)
		}
		got, ok := r.Taint(tpl.Refs()[0].Path)
		if ok != c.ok || ok && got != c.want {
			t.Errorf("%s = %v,%v want %v,%v", c.path, got, ok, c.want, c.ok)
		}
	}
	if _, ok := r.Taint(nil); ok {
		t.Error("empty path is not a leaf")
	}
	if _, ok := r.Taint([]smart.Seg{{Index: 1, IsIndex: true}}); ok {
		t.Error("index root is not a leaf")
	}
}

func TestCheckTaintThroughTheRegistry(t *testing.T) {
	r := registry.Default()
	tpl, err := smart.Parse("{{issue.key}} {{issue.description_text}} {{issue.nope}}")
	if err != nil {
		t.Fatal(err)
	}
	if errs := tpl.CheckTaint(r, false); len(errs) != 1 || errs[0].Code != smart.CodeUnknownField {
		t.Fatalf("internal sink: %v", errs)
	}
	errs := tpl.CheckTaint(r, true)
	if len(errs) != 2 || errs[0].Code != smart.CodeInternalToExternal || errs[1].Code != smart.CodeUnknownField {
		t.Fatalf("external sink: %v", errs)
	}
}

// Every leaf is found by its own path with wildcards filled in, and a more specific leaf is never shadowed by a wildcard one.
func TestEveryLeafResolvesToItself(t *testing.T) {
	r := registry.Default()
	for _, n := range r.Namespaces() {
		for _, l := range n.Leaves {
			p := strings.NewReplacer("**", "zz.zz", "*", "zz", "[]", "[0]").Replace(l.Path)
			tpl, err := smart.Parse("{{ " + p + " }}")
			if err != nil {
				t.Fatalf("%s: %v", p, err)
			}
			got, ok := r.Taint(tpl.Refs()[0].Path)
			if !ok {
				t.Errorf("%s does not resolve", l.Path)
				continue
			}
			if got != l.Taint && !strings.Contains(l.Path, "*") {
				t.Errorf("%s resolves to %v, declared %v", l.Path, got, l.Taint)
			}
		}
	}
}
