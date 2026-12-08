package registry_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/gen/eventcat"
	"github.com/manish96170/draqen-api/internal/rules/registry"
	"github.com/manish96170/draqen-api/internal/rules/smart"
)

var tenTriggers = []string{"issue_created", "issue_updated", "issue_status_changed", "issue_field_changed", "comment_added", "schedule", "sla_warning", "sla_breached", "git_pr_event", "incoming_webhook"}

func TestTenTriggerIDsExactly(t *testing.T) {
	var got []string
	for _, tr := range registry.Default().Triggers() {
		got = append(got, tr.ID)
	}
	if !reflect.DeepEqual(got, tenTriggers) {
		t.Fatalf("triggers = %v", got)
	}
}

func TestTriggerEventsAreCatalogueEvents(t *testing.T) {
	for _, tr := range registry.Default().Triggers() {
		for _, e := range tr.Events {
			if _, ok := eventcat.Lookup(e); !ok {
				t.Errorf("%s: event %q is not in the catalogue", tr.ID, e)
			}
		}
	}
}

func TestTriggersForEvent(t *testing.T) {
	r := registry.Default()
	if got := r.TriggersForEvent("comment.created"); !reflect.DeepEqual(got, []string{"comment_added"}) {
		t.Fatalf("comment.created -> %v", got)
	}
	if got := r.TriggersForEvent("issue.field_changed"); !reflect.DeepEqual(got, []string{"issue_field_changed"}) {
		t.Fatalf("issue.field_changed -> %v", got)
	}
	if got := r.TriggersForEvent("nope.nope"); len(got) != 0 {
		t.Fatalf("unknown event -> %v", got)
	}
}

func TestGitTriggerNeedsEntitlement(t *testing.T) {
	for _, tr := range registry.Default().Triggers() {
		want := ""
		if tr.ID == "git_pr_event" {
			want = "integrations_git"
		}
		if tr.Entitlement != want {
			t.Errorf("%s entitlement = %q", tr.ID, tr.Entitlement)
		}
	}
}

func TestActionsV1(t *testing.T) {
	var got []string
	for _, a := range registry.Default().Actions() {
		got = append(got, a.ID)
	}
	want := []string{"issue.set_fields", "issue.comment.add", "notify", "webhook.call", "issue.create", "issue.cascade", "issue.label.add", "issue.label.remove", "run_macro"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("actions = %v", got)
	}
}

func TestNamespacesAreTheWhitelist(t *testing.T) {
	var got []string
	for _, n := range registry.Default().Namespaces() {
		got = append(got, n.Name)
		if !smart.IsRoot(n.Name) || n.TemplatesOnly != (n.Name == "param") {
			t.Errorf("namespace %q", n.Name)
		}
	}
	if len(got) != 9 {
		t.Fatalf("namespaces = %v", got)
	}
}

func TestFiltersAreKnownToTheParser(t *testing.T) {
	for _, f := range registry.Default().Filters() {
		_, err := smart.Parse("{{ now | " + f + " }}")
		var se *smart.Error
		if asErr(err, &se) && se.Code == smart.CodeUnknownFilter {
			t.Errorf("filter %q is not a smart filter", f)
		}
	}
	if _, err := smart.Parse("{{ now | nosuchfilter }}"); err == nil {
		t.Fatal("control: unknown filter must fail")
	}
}

func TestSnapshotIsStableJSON(t *testing.T) {
	a, err := json.Marshal(registry.Default().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	r2, err := registry.Build(registry.DefaultSpec())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(r2.Snapshot())
	if string(a) != string(b) {
		t.Fatal("two builds differ")
	}
	var back registry.Snapshot
	if err := json.Unmarshal(a, &back); err != nil || !reflect.DeepEqual(back, registry.Default().Snapshot()) {
		t.Fatalf("round trip: %v", err)
	}
	if !strings.Contains(string(a), `"taint":"internal"`) || !strings.Contains(string(a), `"taint":"customer_safe"`) {
		t.Fatal("taint is not written by name")
	}
}

func TestAccessorsReturnCopies(t *testing.T) {
	r := registry.Default()
	tr := r.Triggers()
	tr[0].ID, tr[0].Events[0], tr[0].Filters[0].Key = "x", "x", "x"
	r.Namespaces()[0].Leaves[0].Path = "x"
	r.Actions()[0].ID = "x"
	r.Filters()[0] = "x"
	if r.Triggers()[0].ID != "issue_created" || r.Triggers()[0].Events[0] != "issue.created" || r.Namespaces()[0].Leaves[0].Path == "x" ||
		r.Actions()[0].ID == "x" || r.Filters()[0] == "x" {
		t.Fatal("registry changed through an accessor")
	}
}
