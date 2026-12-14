package filter

// qlCorpus is the shared sample of valid and invalid queries used by the idempotence test and the fuzz seeds.
var qlCorpus = []string{
	``, `login`, `"exact phrase"`, `login "foo bar" -qux`, `priority:high`, `priority<=high`, `p:urgent,low`, `assignee:me`, `assignee:alice,bob`,
	`-assignee:alice`, `status:started`, `status:"In Review"`, `status!=completed`, `team:DQ`, `label:bug,feature`, `-label:bug`, `type:bug`,
	`project:"Web redesign"`, `cycle:current`, `parent:DQ-12`, `is:open`, `is:closed`, `is:unassigned`, `has:due`, `no:assignee`,
	`due<P1W`, `due<+1w`, `due>=2026-01-02`, `created>-2w`, `due:today`, `due<tomorrow`,
	`title.contains:foo`, `title:foo`, `title.starts:Fix`, `title.ends:bug`, `title.eqi:Login`, `description.contains:x`,
	`(priority:1 OR priority:2) team:DQ`, `priority:1 OR priority:2 OR team:DQ`, `a OR b`, `a || b`, `a && b`, `NOT priority:1`, `not login`,
	`-(priority:1 OR team:DQ)`, `assignee.some:(name:alice)`, `assignee.every:(name:alice)`, `assignee.none:(name:alice)`,
	`labels:(name:bug is_customer_visible:true)`, `state:(type:started)`, `@alice`, `@priority:high`, `estimate>3 estimate<=10`,
	`has_sla:true`, `origin:native`, `sla_state:breached,at_risk`, `priority!=3`, `title!:x`, `search:"a b"`, `cf.area:x`,
	`labl:bug`, `priority:hgh`, `"abc`, `((`, `)`, `title:x OR`, `OR`, `AND`, `-`, `NOT`, `:`, `a:`, `a:(`, `due<abc`, `priority:9`,
	`priority>`, `title>3`, `estimate:1.5`, `((((((((x))))))))`, "a\x00b", "\xff\xfe", `x:"é😀"`, `😀`, `a,b`, `,`, `=`, `!=`, `-(`, `- x`,
}
