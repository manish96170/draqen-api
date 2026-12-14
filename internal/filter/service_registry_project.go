package filter

// projectFields are the project keys of 04 9.7.
var projectFields = []Field{
	sid("id"),
	str("name"),
	str("slug"),
	one("status", TStatus, "project_status"),
	enm("health", "on_track", "at_risk", "off_track"),
	num("priority").rng(0, 4).al("p"),
	one("lead", TUser, "user"),
	many("members", TUser, "user"),
	many("teams", TTeam, "team"),
	many("labels", TLabel, "label").al("label"),
	dat("start_date"),
	dat("target_date").al("target"),
	dtm("started_at"),
	dtm("completed_at"),
	dtm("created_at").al("created"),
	dtm("updated_at").al("updated"),
	num("progress_pct").rng(0, 100),
	many("milestones", TMilestone, "milestone"),
	many("dependencies", TID, "project"),
}
