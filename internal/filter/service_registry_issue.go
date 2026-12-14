package filter

const (
	atomFinancial = "customer.financial.read"
	atomSecurity  = "security.level.read"
)

var states = []string{"triage", "backlog", "unstarted", "started", "completed", "canceled"}

// issueScalars are the issue keys that compile to a column of issues (02 6.1).
var issueScalars = []Field{
	sid("id"),
	str("identifier").cust(),
	num("number").rng(0, 2147483647),
	str("title").ci().cust(),
	str("description"),
	num("priority").rng(0, 4).al("p").cust(),
	num("estimate").rng(0, 1000000),
	dat("due_date").al("due"),
	dat("start_date"),
	dtm("created_at").al("created").cust(),
	dtm("updated_at").al("updated").cust(),
	dtm("started_at"),
	dtm("completed_at"),
	dtm("canceled_at"),
	dtm("archived_at"),
	enm("origin", "native", "imported", "synced"),
	str("origin_source"),
	enm("triage_state", "pending", "snoozed", "accepted", "declined", "duplicate"),
	enm("visibility", "internal", "customer_shared"),
	enm("channel", "email", "form", "slack", "api", "web", "import"),
	bl("has_sla"),
	enm("sla_state", "none", "ok", "at_risk", "breached", "paused", "met"),
	dtm("sla_due"),
	dtm("last_customer_reply_at"),
	bl("has_blockers"),
	num("demand.request_count").rng(0, 2147483647),
	num("demand.customer_count").rng(0, 2147483647),
	num("demand.revenue").atom(atomFinancial).remote(),
	fts("search").cust(),
}
