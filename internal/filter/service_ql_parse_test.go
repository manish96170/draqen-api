package filter

import "testing"

type parseCase struct{ q, want string }

func runParse(t *testing.T, e Entity, cases []parseCase) {
	t.Helper()
	for _, c := range cases {
		r := Parse(e, c.q, ParseOpts{})
		if len(r.Diagnostics) > 0 {
			t.Errorf("%q: unexpected diagnostics %+v", c.q, r.Diagnostics)
			continue
		}
		if got := string(Canonical(r.AST)); got != c.want {
			t.Errorf("%q:\n got %s\nwant %s", c.q, got, c.want)
		}
	}
}

// One case per production of the EBNF of F07 8.4.1 and per row of the mapping table of 8.4.2.
func TestQLParseGrammar(t *testing.T) {
	runParse(t, EntityIssue, []parseCase{
		{``, `{}`}, {`   `, `{}`},
		{`login`, `{"search":{"contains":"login"}}`},
		{`"exact phrase"`, `{"search":{"contains":"\"exact phrase\""}}`},
		{`login "foo bar" -qux`, `{"search":{"contains":"login \"foo bar\" -qux"}}`},
		{`a b OR c`, `{"or":[{"search":{"contains":"a b"}},{"search":{"contains":"c"}}]}`},
		{`priority:1 OR priority:2`, `{"or":[{"priority":{"eq":1}},{"priority":{"eq":2}}]}`},
		{`priority:1 or priority:2 || priority:3`, `{"or":[{"priority":{"eq":1}},{"priority":{"eq":2}},{"priority":{"eq":3}}]}`},
		{`priority:1 AND team:DQ`, `{"priority":{"eq":1},"team":{"eq":"DQ"}}`},
		{`priority:1 and team:DQ && estimate:2`, `{"estimate":{"eq":2},"priority":{"eq":1},"team":{"eq":"DQ"}}`},
		{`(priority:1 OR priority:2) team:DQ`, `{"or":[{"priority":{"eq":1}},{"priority":{"eq":2}}],"team":{"eq":"DQ"}}`},
		{`priority:1 OR (estimate:2 team:DQ)`, `{"or":[{"estimate":{"eq":2},"team":{"eq":"DQ"}},{"priority":{"eq":1}}]}`},
		{`NOT priority:1`, `{"priority":{"neq":1}}`},
		{`not priority:1`, `{"priority":{"neq":1}}`},
		{`--priority:1`, `{"priority":{"eq":1}}`},
		{`NOT -priority:1`, `{"priority":{"eq":1}}`},
		{`-(priority:1 OR team:DQ)`, `{"priority":{"neq":1},"team":{"neq":"DQ"}}`},
		{`-(priority:1 team:DQ)`, `{"or":[{"priority":{"neq":1}},{"team":{"neq":"DQ"}}]}`},
	})
}

func TestQLParseOperators(t *testing.T) {
	runParse(t, EntityIssue, []parseCase{
		{`priority:2`, `{"priority":{"eq":2}}`}, {`priority=2`, `{"priority":{"eq":2}}`}, {`priority:1,2`, `{"priority":{"in":[1,2]}}`},
		{`priority!=2`, `{"priority":{"neq":2}}`}, {`priority!:2`, `{"priority":{"neq":2}}`}, {`priority!=1,2`, `{"priority":{"nin":[1,2]}}`},
		{`priority<2`, `{"priority":{"lt":2}}`}, {`priority<=high`, `{"priority":{"lte":2}}`}, {`priority>2`, `{"priority":{"gt":2}}`}, {`priority>=2`, `{"priority":{"gte":2}}`},
		{`-priority<2`, `{"priority":{"gte":2}}`}, {`-priority<=2`, `{"priority":{"gt":2}}`}, {`-priority:1,2`, `{"priority":{"nin":[1,2]}}`},
		{`title:foo`, `{"title":{"containsIgnoreCase":"foo"}}`}, {`title=Foo`, `{"title":{"eq":"Foo"}}`}, {`title!:foo`, `{"title":{"notContainsIgnoreCase":"foo"}}`},
		{`title.contains:Foo`, `{"title":{"containsIgnoreCase":"Foo"}}`}, {`title.icontains:Foo`, `{"title":{"containsIgnoreCase":"Foo"}}`},
		{`description.contains:Foo`, `{"description":{"contains":"Foo"}}`}, {`description.icontains:Foo`, `{"description":{"containsIgnoreCase":"Foo"}}`},
		{`title.starts:Fix`, `{"title":{"startsWith":"Fix"}}`}, {`title.ends:bug`, `{"title":{"endsWith":"bug"}}`}, {`title.eqi:Login`, `{"title":{"eqIgnoreCase":"Login"}}`},
		{`-title.starts:Fix`, `{"title":{"notStartsWith":"Fix"}}`}, {`-title.ends:x`, `{"title":{"notEndsWith":"x"}}`}, {`-title.eqi:x`, `{"title":{"neqIgnoreCase":"x"}}`},
		{`-title.contains:x`, `{"title":{"notContainsIgnoreCase":"x"}}`}, {`-description.contains:x`, `{"description":{"notContains":"x"}}`},
		{`TITLE:foo`, `{"title":{"containsIgnoreCase":"foo"}}`}, {`title:"a b"`, `{"title":{"containsIgnoreCase":"a b"}}`}, {`title:"a \"b\""`, `{"title":{"containsIgnoreCase":"a \"b\""}}`},
		{`search:"a b"`, `{"search":{"contains":"a b"}}`}, {`-search:x`, `{"search":{"notContains":"x"}}`}, {`has_sla:true`, `{"has_sla":{"eq":true}}`},
		{`has_sla:FALSE`, `{"has_sla":{"eq":false}}`}, {`origin:native,synced`, `{"origin":{"in":["native","synced"]}}`}, {`origin:Native`, `{"origin":{"eq":"native"}}`},
		{`estimate:2`, `{"estimate":{"eq":2}}`},
	})
}

func TestQLParseSugar(t *testing.T) {
	runParse(t, EntityIssue, []parseCase{
		{`assignee:me`, `{"assignee":{"id":{"eq":"me"}}}`}, {`assignee:alice`, `{"assignee":{"name":{"eqIgnoreCase":"alice"}}}`},
		{`a:alice,bob`, `{"or":[{"assignee":{"name":{"eqIgnoreCase":"alice"}}},{"assignee":{"name":{"eqIgnoreCase":"bob"}}}]}`}, {`-assignee:alice`, `{"assignee":{"none":{"name":{"eqIgnoreCase":"alice"}}}}`},
		{`assignee!=me`, `{"assignee":{"none":{"id":{"eq":"me"}}}}`}, {`assignee:11111111-2222-3333-4444-555555555555`, `{"assignee":{"id":{"eq":"11111111-2222-3333-4444-555555555555"}}}`},
		{`label:bug`, `{"labels":{"name":{"eqIgnoreCase":"bug"}}}`}, {`labels:bug,feature`, `{"or":[{"labels":{"name":{"eqIgnoreCase":"bug"}}},{"labels":{"name":{"eqIgnoreCase":"feature"}}}]}`},
		{`-label:bug`, `{"labels":{"none":{"name":{"eqIgnoreCase":"bug"}}}}`}, {`status:started`, `{"state":{"type":{"eq":"started"}}}`},
		{`status:started,backlog`, `{"state":{"type":{"in":["backlog","started"]}}}`}, {`status:"In Review"`, `{"state":{"name":{"eqIgnoreCase":"In Review"}}}`},
		{`status!=completed`, `{"state":{"type":{"neq":"completed"}}}`}, {`team:DQ`, `{"team":{"eq":"DQ"}}`}, {`team!=DQ`, `{"team":{"neq":"DQ"}}`},
		{`priority:high`, `{"priority":{"eq":2}}`}, {`priority:URGENT`, `{"priority":{"eq":1}}`}, {`priority:none`, `{"priority":{"eq":0}}`},
		{`type:bug`, `{"issue_type":{"name":{"eqIgnoreCase":"bug"}}}`}, {`project:"Web redesign"`, `{"project":{"name":{"eqIgnoreCase":"Web redesign"}}}`},
		{`cycle:current`, `{"cycle":{"eq":"current"}}`}, {`cycle:next`, `{"cycle":{"eq":"next"}}`}, {`parent:DQ-12`, `{"parent":{"eq":"DQ-12"}}`},
		{`is:open`, `{"state":{"type":{"in":["backlog","started","triage","unstarted"]}}}`}, {`is:closed`, `{"state":{"type":{"in":["canceled","completed"]}}}`},
		{`is:unassigned`, `{"assignee":{"null":true}}`}, {`has:due`, `{"due_date":{"null":false}}`}, {`no:assignee`, `{"assignee":{"null":true}}`},
		{`no:labels`, `{"labels":{"null":true}}`}, {`-has:due`, `{"due_date":{"null":true}}`}, {`-no:due`, `{"due_date":{"null":false}}`},
		{`@alice`, `{"search":{"contains":"@alice"}}`}, {`@priority:high`, `{"priority":{"eq":2}}`}, {`@status:started`, `{"state":{"type":{"eq":"started"}}}`},
	})
}

func TestQLParseDates(t *testing.T) {
	runParse(t, EntityIssue, []parseCase{
		{`due<P1W`, `{"due_date":{"lt":"P1W"}}`}, {`due<+1w`, `{"due_date":{"lt":"P1W"}}`}, {`due<-2w`, `{"due_date":{"lt":"-P2W"}}`},
		{`created>-2w`, `{"created_at":{"gt":"-P2W"}}`}, {`created>-P2W`, `{"created_at":{"gt":"-P2W"}}`}, {`due>=2026-01-02`, `{"due_date":{"gte":"2026-01-02"}}`},
		{`created<"2026-01-02T10:00:00Z"`, `{"created_at":{"lt":"2026-01-02T10:00:00Z"}}`}, {`created<"2026-01-02T10:00:00+02:00"`, `{"created_at":{"lt":"2026-01-02T10:00:00+02:00"}}`},
		{`due:today`, `{"due_date":{"eq":"P0D"}}`}, {`due<tomorrow`, `{"due_date":{"lt":"P1D"}}`}, {`due>yesterday`, `{"due_date":{"gt":"-P1D"}}`},
		{`due<3d`, `{"due_date":{"lt":"P3D"}}`}, {`due<-1mo`, `{"due_date":{"lt":"-P1M"}}`}, {`due<2y`, `{"due_date":{"lt":"P2Y"}}`}, {`due<-5h`, `{"due_date":{"lt":"-PT5H"}}`},
		{`due<-30m`, `{"due_date":{"lt":"-PT30M"}}`}, {`due<-P1DT2H`, `{"due_date":{"lt":"-P1DT2H"}}`}, {`due<P100Y`, `{"due_date":{"lt":"P100Y"}}`},
		{`-due<-2w`, `{"due_date":{"gte":"-P2W"}}`},
	})
}

func TestQLParseNested(t *testing.T) {
	runParse(t, EntityIssue, []parseCase{
		{`assignee:(name:alice)`, `{"assignee":{"name":{"containsIgnoreCase":"alice"}}}`},
		{`assignee.some:(name=alice)`, `{"assignee":{"name":{"eq":"alice"}}}`},
		{`assignee.every:(name=alice)`, `{"assignee":{"every":{"name":{"eq":"alice"}}}}`},
		{`assignee.none:(name=alice)`, `{"assignee":{"none":{"name":{"eq":"alice"}}}}`},
		{`labels:(name:bug is_customer_visible:true)`, `{"labels":{"is_customer_visible":{"eq":true},"name":{"containsIgnoreCase":"bug"}}}`},
		{`state:(type:started)`, `{"state":{"type":{"eq":"started"}}}`}, {`-assignee.some:(name=a)`, `{"assignee":{"none":{"name":{"eq":"a"}}}}`},
		{`-assignee.none:(name=a)`, `{"assignee":{"name":{"eq":"a"}}}`}, {`-assignee.every:(name=a)`, `{"assignee":{"name":{"neq":"a"}}}`},
		{`labels:(name=a OR name=b)`, `{"labels":{"or":[{"name":{"eq":"a"}},{"name":{"eq":"b"}}]}}`},
		{`project:(name=x lead:(name=y))`, `{"project":{"lead":{"name":{"eq":"y"}},"name":{"eq":"x"}}}`},
		{`labels.name.starts:bu`, `{"labels":{"name":{"startsWith":"bu"}}}`}, {`state.type:started`, `{"state":{"type":{"eq":"started"}}}`},
		{`customer.tier:gold`, `{"customer.tier":{"name":{"eqIgnoreCase":"gold"}}}`}, {`customer:acme`, `{"customer":{"name":{"eqIgnoreCase":"acme"}}}`},
	})
	runParse(t, EntityProject, []parseCase{{`web`, `{"name":{"containsIgnoreCase":"web"}}`}, {`status:(category:started)`, `{"status":{"category":{"eq":"started"}}}`},
		{`health:at_risk`, `{"health":{"eq":"at_risk"}}`}})
	runParse(t, EntityCustomer, []parseCase{{`acme health_band:good`, `{"health_band":{"eq":"good"},"name":{"containsIgnoreCase":"acme"}}`}})
}
