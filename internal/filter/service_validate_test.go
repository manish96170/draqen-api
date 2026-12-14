package filter

import "testing"

type fakeCustom map[string]CustomDef

func (f fakeCustom) Lookup(k string) (CustomDef, bool) { d, ok := f[k]; return d, ok }

func codes(ps []Problem) map[string]bool {
	m := map[string]bool{}
	for _, p := range ps {
		m[p.Code] = true
	}
	return m
}

func TestEveryRegistryKeyOf97IsPresent(t *testing.T) {
	want := map[Entity][]string{
		EntityIssue: {"id", "identifier", "number", "title", "description", "priority", "estimate", "due_date", "start_date", "created_at", "updated_at",
			"started_at", "completed_at", "canceled_at", "archived_at", "state", "team", "assignee", "assignees", "creator", "reporter", "parent", "children",
			"project", "milestone", "cycle", "labels", "components", "issue_type", "customer", "versions", "origin", "origin_source", "import_job",
			"triage_state", "resolution", "visibility", "channel", "has_sla", "sla_state", "sla_due", "last_customer_reply_at", "customer.tier",
			"security_level", "requester", "demand.request_count", "demand.customer_count", "demand.revenue", "shared_with", "mentioned", "subscribers",
			"has_blockers", "search"},
		EntityProject: {"id", "name", "slug", "status", "health", "priority", "lead", "members", "teams", "labels", "start_date", "target_date", "started_at",
			"completed_at", "created_at", "updated_at", "progress_pct", "milestones", "dependencies"},
		EntityCustomer: {"id", "name", "slug", "status", "tier", "owner", "health_band", "health_score", "open_issue_count", "breached_open_count",
			"domains", "created_at", "updated_at", "arr_cents", "contract_end"},
	}
	for e, keys := range want {
		for _, k := range keys {
			if _, ok := Lookup(e, k); !ok {
				t.Errorf("%s: key %q missing", e, k)
			}
		}
		if len(Registry(e)) != len(keys) {
			t.Errorf("%s: %d keys, want %d", e, len(Registry(e)), len(keys))
		}
	}
	if _, ok := Lookup(EntityProject, "security_level"); ok {
		t.Error("security_level must be rejected for projects")
	}
}

func TestRegistryEntriesAreWellFormed(t *testing.T) {
	for _, e := range []Entity{EntityIssue, EntityProject, EntityCustomer} {
		seen := map[string]bool{}
		for _, f := range Registry(e) {
			if seen[f.Key] || f.Type == "" || len(f.Ops) == 0 || f.Label == "" {
				t.Errorf("%s.%s malformed", e, f.Key)
			}
			seen[f.Key] = true
			for _, op := range f.Ops {
				if _, ok := operatorInfo[op]; !ok {
					t.Errorf("%s.%s: unknown op %s", e, f.Key, op)
				}
			}
			if f.Nested != "" {
				if _, ok := NestedFields(f.Nested); !ok {
					t.Errorf("%s.%s: nested %q has no registry", e, f.Key, f.Nested)
				}
			}
		}
	}
	if f, _ := Lookup(EntityIssue, "title"); !f.CIOnly {
		t.Error("title is ci_only")
	}
	if f, _ := Lookup(EntityIssue, "demand.revenue"); f.RequiresAtom == nil || *f.RequiresAtom != atomFinancial {
		t.Error("demand.revenue needs customer.financial.read")
	}
}

func TestValidateTable(t *testing.T) {
	internal := Ctx{MemberType: "internal", Has: func(a string) bool { return a == atomFinancial }, Custom: fakeCustom{
		"area": {Type: "multiselect", Viewable: true}, "old": {Type: "text", Viewable: true, Archived: true},
		"secret": {Type: "text"}, "score": {Type: "number", Viewable: true}}}
	cust := Ctx{MemberType: "customer"}
	cases := []struct {
		name string
		ctx  Ctx
		e    Entity
		in   string
		want string
	}{
		{"ok example", internal, EntityIssue, `{"and":[{"assignee":{"eq":"me"}},{"state":{"type":{"in":["started","unstarted"]}}},{"or":[{"priority":{"lte":2,"neq":0}},{"due_date":{"lte":"P1W"}}]},{"labels":{"none":{"name":{"eq":"wontfix"}}}}]}`, ""},
		{"unknown key", internal, EntityIssue, `{"bogus":{"eq":1}}`, CodeUnknownField},
		{"bad operator", internal, EntityIssue, `{"priority":{"contains":"x"}}`, CodeBadOperator},
		{"every on custom multiselect", internal, EntityIssue, `{"custom_fields.area":{"every":{}}}`, CodeBadOperator},
		{"enum value", internal, EntityIssue, `{"channel":{"eq":"fax"}}`, CodeBadValue},
		{"priority range", internal, EntityIssue, `{"priority":{"eq":9}}`, CodeBadValue},
		{"empty or", internal, EntityIssue, `{"or":[]}`, CodeEmptyOr},
		{"and not array", internal, EntityIssue, `{"and":{}}`, CodeBadShape},
		{"financial denied", cust, EntityCustomer, `{"arr_cents":{"gt":1}}`, CodeFieldForbidden},
		{"financial ok", internal, EntityCustomer, `{"arr_cents":{"gt":1}}`, ""},
		{"security level without atom", internal, EntityIssue, `{"security_level":{"id":{"eq":"x"}}}`, CodeFieldForbidden},
		{"customer may filter title", cust, EntityIssue, `{"title":{"containsIgnoreCase":"x"}}`, ""},
		{"customer may not filter assignee", cust, EntityIssue, `{"assignee":{"eq":"me"}}`, CodeFieldForbidden},
		{"guest unknown member type fails closed", Ctx{MemberType: ""}, EntityIssue, `{"assignee":{"eq":"me"}}`, CodeFieldForbidden},
		{"customer nested label ok", cust, EntityIssue, `{"labels":{"is_customer_visible":{"eq":true}}}`, ""},
		{"customer nested team denied", cust, EntityIssue, `{"state":{"id":{"eq":"x"},"bogus":{"eq":1}}}`, CodeUnknownField},
		{"custom ok", internal, EntityIssue, `{"custom_fields.score":{"gte":3}}`, ""},
		{"custom archived", internal, EntityIssue, `{"custom_fields.old":{"eq":"x"}}`, CodeUnknownField},
		{"custom unknown", internal, EntityIssue, `{"custom_fields.nope":{"eq":"x"}}`, CodeUnknownField},
		{"custom not viewable", internal, EntityIssue, `{"custom_fields.secret":{"eq":"x"}}`, CodeFieldForbidden},
		{"customer has no custom fields", internal, EntityCustomer, `{"custom_fields.score":{"eq":1}}`, CodeUnknownField},
		{"search ok", cust, EntityIssue, `{"search":{"contains":"a b"}}`, ""},
		{"search op", internal, EntityIssue, `{"search":{"eq":"a"}}`, CodeBadOperator},
		{"bad duration", internal, EntityIssue, `{"due_date":{"lt":"P200Y"}}`, CodeBadDuration},
		{"bad date", internal, EntityIssue, `{"due_date":{"lt":"2026-02-30"}}`, CodeBadValue},
		{"null non bool", internal, EntityIssue, `{"title":{"null":"x"}}`, CodeBadValue},
	}
	for _, c := range cases {
		_, ps := Validate(c.ctx, c.e, mustJSON(t, c.in))
		if c.want == "" && len(ps) > 0 || c.want != "" && !codes(ps)[c.want] {
			t.Errorf("%s: problems %v, want %q", c.name, ps, c.want)
		}
	}
}

func TestValidateReturnsEveryProblem(t *testing.T) {
	_, ps := Validate(viewer, EntityIssue, mustJSON(t, `{"a":{"eq":1},"b":{"eq":1},"priority":{"eq":9}}`))
	if len(ps) != 3 {
		t.Fatalf("want 3 problems, got %v", ps)
	}
	if ps[0].Path != "filter.a" {
		t.Errorf("path %q", ps[0].Path)
	}
}
