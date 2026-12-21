package filter

import (
	"fmt"
	"strings"
	"testing"
)

type errCase struct {
	q     string
	diags string // code start-end [suggestion texts]; several separated by " | "
	ast   string // best partial AST
}

func dump(ds []Diag) string {
	var out []string
	for _, d := range ds {
		s := fmt.Sprintf("%s %d-%d", d.Code, d.Start, d.End)
		if len(d.Suggestions) > 0 {
			var ts []string
			for _, g := range d.Suggestions {
				ts = append(ts, g.Text)
			}
			s += " [" + strings.Join(ts, ",") + "]"
		}
		out = append(out, s)
	}
	return strings.Join(out, " | ")
}

func runErrors(t *testing.T, e Entity, cases []errCase) {
	t.Helper()
	for _, c := range cases {
		r := Parse(e, c.q, ParseOpts{})
		if got := dump(r.Diagnostics); got != c.diags {
			t.Errorf("%q diagnostics:\n got %s\nwant %s", c.q, got, c.diags)
		}
		if got := string(Canonical(r.AST)); got != c.ast {
			t.Errorf("%q partial AST:\n got %s\nwant %s", c.q, got, c.ast)
		}
	}
}

func TestQLErrorsExact(t *testing.T) {
	runErrors(t, EntityIssue, []errCase{
		{`"abc`, `ql.unterminated_string 0-4`, `{"search":{"contains":"\"abc\""}}`},
		{`title:"abc`, `ql.unterminated_string 6-10`, `{"title":{"containsIgnoreCase":"abc"}}`},
		{`(priority:1`, `ql.unbalanced_paren 0-1`, `{"priority":{"eq":1}}`},
		{`priority:1)`, `ql.unbalanced_paren 10-11`, `{"priority":{"eq":1}}`},
		{`()`, `ql.empty_group 0-2`, `{}`},
		{`assignee:() b`, ``, `{"assignee":{},"search":{"contains":"b"}}`},
		{`zz:() b`, `ql.unknown_field 0-2`, `{"search":{"contains":"b"}}`},
		{`priority:1 or ()`, `ql.empty_group 14-16`, `{"priority":{"eq":1}}`},
		{`assignee.with:()`, `ql.empty_group 14-16`, `{}`},
		{`-assignee.every:()`, `ql.negation_unsupported 16-18`, `{}`},
		{`assignee.in:(a)`, `ql.unexpected_token 12-13`, `{}`},
		{`labl:bug`, `ql.unknown_field 0-4 [label,labels]`, `{}`},
		{`assignee:me priorty:1`, `ql.unknown_field 12-19 [priority]`, `{"assignee":{"id":{"eq":"me"}}}`},
		{`stat:started`, `ql.unknown_field 0-4 [state,status]`, `{}`},
		{`zzzzzz:1 priority:2`, `ql.unknown_field 0-6`, `{"priority":{"eq":2}}`},
		{`name:x`, `ql.unknown_field 0-4`, `{}`},
		{`title>3`, `ql.bad_operator_for_type 0-6`, `{}`},
		{`state<3`, `ql.bad_operator_for_type 0-6`, `{}`},
		{`has_sla<1`, `ql.bad_operator_for_type 0-8`, `{}`},
		{`priority:hgh`, `ql.bad_number 9-12 [high]`, `{}`},
		{`priority:9`, `ql.bad_number 9-10`, `{}`},
		{`estimate:abc`, `ql.bad_number 9-12`, `{}`},
		{`estimate:1.5`, `ql.bad_number 9-12`, `{}`},
		{`origin:nativ`, `ql.unknown_value 7-12 [native]`, `{}`},
		{`origin:zzz`, `ql.unknown_value 7-10`, `{}`},
		{`has_sla:maybe`, `ql.unknown_value 8-13`, `{}`},
		{`is:opne`, `ql.unknown_value 3-7 [open]`, `{}`},
		{`due<abc`, `ql.bad_date 4-7`, `{}`},
		{`due<2026-13-45`, `ql.bad_date 4-14`, `{}`},
		{`due<-P1X`, `ql.bad_duration 4-8`, `{}`},
		{`due<101y`, `ql.bad_duration 4-8`, `{}`},
		{`due<P101Y`, `ql.bad_duration 4-9`, `{}`},
		{`assignee.every:(name=x)`, ``, `{"assignee":{"every":{"name":{"eq":"x"}}}}`},
		{`labels.every:(name=x) priority:`, `ql.unexpected_token 30-31`, `{"labels":{"every":{"name":{"eq":"x"}}}}`},
		{`state.every:(name=x)`, `ql.every_not_allowed 0-13`, `{}`},
		{`priority.some:(x)`, `ql.bad_operator_for_type 0-15`, `{}`},
		{`assignee.some:name`, `ql.unexpected_token 0-14`, `{}`},
		{`priority:1 OR`, `ql.unexpected_token 11-13`, `{"priority":{"eq":1}}`},
		{`OR priority:1`, `ql.unexpected_token 0-2`, `{"priority":{"eq":1}}`},
		{`priority:1 AND`, `ql.unexpected_token 11-14`, `{"priority":{"eq":1}}`},
		{`priority:1 OR OR team:DQ`, `ql.unexpected_token 14-16`, `{"or":[{"priority":{"eq":1}},{"team":{"eq":"DQ"}}]}`},
		{`priority:`, `ql.unexpected_token 8-9`, `{}`},
		{`priority: 1`, `ql.unexpected_token 8-9`, `{"search":{"contains":"1"}}`},
		{`priority:1,`, `ql.unexpected_token 10-11`, `{"priority":{"eq":1}}`},
		{`priority:1, 2`, `ql.unexpected_token 10-11`, `{"priority":{"eq":1},"search":{"contains":"2"}}`},
		{`a ~ b`, `ql.unexpected_token 2-3`, `{"search":{"contains":"a b"}}`},
		{`- x`, `ql.unexpected_token 0-1`, `{"search":{"contains":"x"}}`},
		{`:`, `ql.unexpected_token 0-1`, `{}`},
		{`-`, `ql.unexpected_token 0-1`, `{}`},
		{`ql.unknown(`, `ql.unexpected_token 10-11 | ql.unbalanced_paren 10-11`, `{"search":{"contains":"ql.unknown"}}`},
		{`secure.level:x`, `ql.unknown_field 0-12`, `{}`},
		{`no:nope`, `ql.unknown_field 3-7 [type]`, `{}`},
		{`has:priority,x`, `ql.unexpected_token 12-14`, `{}`},
		{`cf.x:1`, `ql.unknown_field 0-4`, `{}`},
		{`a:(b:(c`, `ql.unbalanced_paren 2-3 | ql.unknown_field 3-4 | ql.unbalanced_paren 5-6`, `{}`},
	})
}
