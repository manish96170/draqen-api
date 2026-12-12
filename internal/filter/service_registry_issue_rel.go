package filter

// issueRelations are the issue keys that name another entity (state, people, planning containers, links, security).
var issueRelations = []Field{
	one("state", TStatus, "state").al("status").cust(),
	one("team", TTeam, "team"),
	many("assignee", TUser, "user").al("a", "assigned"),
	many("assignees", TUser, "user"),
	one("creator", TUser, "user"),
	one("reporter", TUser, "user"),
	one("requester", TUser, "user"),
	one("parent", TID, "issue"),
	many("children", TID, "issue"),
	one("project", TProject, "project"),
	one("milestone", TMilestone, "milestone"),
	one("cycle", TCycle, "cycle"),
	many("labels", TLabel, "label").al("label").cust(),
	many("components", TComponent, "component"),
	one("issue_type", TIssueType, "issue_type").al("type"),
	one("customer", TCustomer, "customer"),
	one("customer.tier", TCustomer, "tier"),
	many("versions", TVersion, "version"),
	sid("import_job"),
	one("resolution", TID, "resolution"),
	one("security_level", TSecurityLevel, "security_level").atom(atomSecurity).remote(),
	many("shared_with", TID, "").remote(),
	many("mentioned", TUser, "user").remote(),
	many("subscribers", TUser, "user"),
}
