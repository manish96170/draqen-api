package validate_test

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/validate"
)

func id(n int) uuid.UUID { return uuid.MustParse(fmt.Sprintf("00000000-0000-4000-8000-%012d", n)) }

func st(n int, cat string, def bool) draft.Status {
	return draft.Status{ID: id(n), NameI18n: map[string]string{"en": cat}, Category: cat, Color: "#8A8F98", IsDefault: def, SortKey: fmt.Sprint(n)}
}

func edge(n, from, to int) draft.Transition {
	t := draft.Transition{ID: id(n), ToStatusID: id(to), IsEnabled: true, AccessMode: "everyone", ACL: []draft.Subject{}, Gates: []draft.Gate{}}
	if from != 0 {
		f := id(from)
		t.FromStatusID = &f
	}
	return t
}

// good: backlog(default) -> started -> completed, canceled; every status reachable.
func good() draft.Doc {
	return draft.Doc{V: 1, Statuses: []draft.Status{st(1, "backlog", true), st(2, "started", false), st(3, "completed", false), st(4, "canceled", false)},
		Transitions: []draft.Transition{edge(10, 1, 2), edge(11, 2, 3), edge(12, 2, 4)}}
}

func codes(items []validate.Item) (out []string) {
	for _, i := range items {
		out = append(out, i.Code)
	}
	return
}

func has(items []validate.Item, code string) bool {
	for _, i := range items {
		if i.Code == code {
			return true
		}
	}
	return false
}

func strictFacts() validate.Facts {
	return validate.Facts{Teams: []validate.TeamUse{{TeamID: id(500), Mode: validate.ModeStrict}}, Gates: gates.Launch(gates.Deps{}), HasEntitlement: func(string) bool { return true }}
}

func TestGoodDocPasses(t *testing.T) {
	if r := validate.Run(validate.Input{Draft: good(), Facts: strictFacts()}); !r.OK || len(r.Warnings) != 0 || r.Stats["statuses"] != 4 {
		t.Fatalf("%+v", r)
	}
}

type vcase struct {
	name   string
	code   string
	warn   bool
	mutate func(*validate.Input)
}

func restricted(d *draft.Doc, acl ...draft.Subject) {
	d.Transitions[0].AccessMode = "restricted"
	d.Transitions[0].ACL = acl
}

func structCases() []vcase {
	return []vcase{
		{"no default", validate.CodeNoDefault, false, func(i *validate.Input) { i.Draft.Statuses[0].IsDefault = false }},
		{"two defaults", validate.CodeOneDefault, false, func(i *validate.Input) { i.Draft.Statuses[1].IsDefault = true }},
		{"default category", validate.CodeDefaultCategory, false, func(i *validate.Input) { i.Draft.Statuses[0].Category = "started" }},
		{"no completed", validate.CodeNoCompleted, false, func(i *validate.Input) { i.Draft.Statuses[2].Category = "started" }},
		{"no canceled", validate.CodeNoCanceled, false, func(i *validate.Input) { i.Draft.Statuses[3].Category = "started" }},
		{"duplicate not canceled", validate.CodeDuplicateNotCancel, false, func(i *validate.Input) { i.Draft.Statuses[1].SystemKey = "duplicate" }},
	}
}

func shapeCases() []vcase {
	return []vcase{
		{"too many", validate.CodeTooManyStatuses, false, func(i *validate.Input) {
			for n := 0; n < 27; n++ {
				i.Draft.Statuses = append(i.Draft.Statuses, st(100+n, "started", false))
			}
		}},
		{"unreachable", validate.CodeStatusUnreachable, false, func(i *validate.Input) { i.Draft.Transitions = i.Draft.Transitions[:2] }},
		{"strict without transitions", validate.CodeStrictNoTransition, false, func(i *validate.Input) { i.Draft.Transitions = nil }},
		{"strict all disabled", validate.CodeStrictNoTransition, false, func(i *validate.Input) {
			for n := range i.Draft.Transitions {
				i.Draft.Transitions[n].IsEnabled = false
			}
		}},
	}
}

func aclGateCases() []vcase {
	return []vcase{
		{"acl empty allow", validate.CodeACLEmptyAllow, false, func(i *validate.Input) { restricted(&i.Draft) }},
		{"acl only deny", validate.CodeACLEmptyAllow, false, func(i *validate.Input) {
			r := id(60)
			restricted(&i.Draft, draft.Subject{SubjectType: "role", RoleID: &r, Effect: "deny"})
		}},
		{"acl only missing role", validate.CodeACLEmptyAllow, false, func(i *validate.Input) {
			r := id(60)
			restricted(&i.Draft, draft.Subject{SubjectType: "role", RoleID: &r, Effect: "allow"})
			i.Facts.RoleExists = func(uuid.UUID) bool { return false }
		}},
		{"acl missing role warns", validate.CodeACLSubjectMissing, true, func(i *validate.Input) {
			r, g := id(60), id(61)
			restricted(&i.Draft, draft.Subject{SubjectType: "role", RoleID: &r, Effect: "allow"}, draft.Subject{SubjectType: "group", GroupID: &g, Effect: "allow"})
			i.Facts.RoleExists = func(uuid.UUID) bool { return false }
			i.Facts.GroupExists = func(uuid.UUID) bool { return true }
		}},
		{"endpoint unknown", validate.CodeEndpointUnknown, false, func(i *validate.Input) { i.Draft.Transitions[0].ToStatusID = id(777) }},
		{"gate unknown type", validate.CodeGateUnknownType, false, func(i *validate.Input) { addGate(i, "nope", `{}`) }},
		{"gate config invalid", validate.CodeGateConfig, false, func(i *validate.Input) { addGate(i, "required_fields", `{"fields":[]}`) }},
		{"gate entitlement", validate.CodeGateEntitlement, false, func(i *validate.Input) {
			addGate(i, "pr_merged", `{"link_kinds":["pr"],"min_merged_links":1}`)
			i.Facts.HasEntitlement = func(string) bool { return false }
		}},
		{"gate wrong transition", validate.CodeGateTransition, false, func(i *validate.Input) {
			addGate(i, "comment_required", `{"visibility":"external","min_length":5,"must_be_new_in_this_change":true}`)
			i.Draft.Transitions[0].Gates[0].TransitionID = id(99)
		}},
		{"unmapped issues", validate.CodeUnmappedIssues, false, func(i *validate.Input) {
			l := good()
			l.Statuses = append(l.Statuses, st(5, "started", false))
			i.Live = &l
			i.Facts.IssueCount, i.Facts.References = map[uuid.UUID]int{id(5): 3}, map[uuid.UUID]int{id(5): 0}
		}},
		{"deleted status referenced", validate.CodeDeletedReferenced, false, func(i *validate.Input) {
			l := good()
			l.Statuses = append(l.Statuses, st(5, "started", false))
			i.Live = &l
			i.Facts.IssueCount, i.Facts.References = map[uuid.UUID]int{id(5): 0}, map[uuid.UUID]int{id(5): 1}
		}},
	}
}

func TestEveryCode(t *testing.T) {
	var cases []vcase
	cases = append(append(append(cases, structCases()...), shapeCases()...), aclGateCases()...)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := validate.Input{Draft: good(), Facts: strictFacts()}
			c.mutate(&in)
			r := validate.Run(in)
			list := r.Errors
			if c.warn {
				list = r.Warnings
			}
			if !has(list, c.code) {
				t.Fatalf("want %s, errors %v warnings %v", c.code, codes(r.Errors), codes(r.Warnings))
			}
			if c.warn && !r.OK {
				t.Fatalf("a warning must not block: %v", codes(r.Errors))
			}
			if !c.warn && r.OK {
				t.Fatal("an error must set ok=false")
			}
		})
	}
}
