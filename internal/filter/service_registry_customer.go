package filter

// customerFields are the customer keys of 04 9.7. The financial keys need customer.financial.read.
var customerFields = []Field{
	sid("id"),
	str("name"),
	str("slug"),
	enm("status", "prospect", "active", "churned", "archived"),
	one("tier", TID, "tier"),
	one("owner", TUser, "user"),
	enm("health_band", "good", "watch", "at_risk"),
	num("health_score"),
	num("open_issue_count").rng(0, 2147483647),
	num("breached_open_count").rng(0, 2147483647),
	many("domains", TString, "domain"),
	dtm("created_at").al("created"),
	dtm("updated_at").al("updated"),
	num("arr_cents").atom(atomFinancial).remote(),
	dat("contract_end").atom(atomFinancial).remote(),
}
