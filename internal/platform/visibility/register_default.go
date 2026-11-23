package visibility

import "github.com/manish96170/draqen-api/internal/platform/authz"

func issueRel(col string) ColSpec {
	return ColSpec{Rel: &Rel{Table: "issues", Key: "issue_id", On: "id", Col: col}}
}

func issueLink(table, col string) ColSpec {
	return ColSpec{Rel: &Rel{Table: table, Key: "issue_id", On: "issue_id", Col: col}}
}

func link(table, col string) ColSpec {
	return ColSpec{Rel: &Rel{Table: table, Key: "id", On: "issue_id", Col: col}}
}

// DefaultRegistry holds the four entities of entities.yaml: issue, comment, project and customer.
func DefaultRegistry() *Registry {
	r := &Registry{}
	specs := []Spec{
		{Entity: "issue", Atom: "issue.read", Table: "issues", Security: true, L2: L2Issue, Cols: map[authz.LogicalCol]ColSpec{
			authz.ColTeam: {Local: "team_id"}, authz.ColProject: {Local: "project_id"}, authz.ColCustomer: {Local: "customer_id"},
			authz.ColCreatedBy: {Local: "created_by_id"}, authz.ColIssueType: {Local: "issue_type_id"},
			authz.ColStatusCat: {Local: "status_category"}, authz.ColVisibility: {Local: "visibility"},
			authz.ColSecurityLevel: {Local: "security_level_id"},
			authz.ColAssignee:      link("issue_assignees", "user_id"), authz.ColLabel: link("issue_labels", "label_id")}},
		{Entity: "comment", Atom: "comment.read", Table: "comments", Security: true, L2: L2Comment, IssueFK: "issue_id",
			InternalCol: "is_internal", InternalAtom: "comment.read.internal", Cols: map[authz.LogicalCol]ColSpec{
				authz.ColTeam: issueRel("team_id"), authz.ColProject: issueRel("project_id"), authz.ColCustomer: issueRel("customer_id"),
				authz.ColCreatedBy: {Local: "created_by_id"}, authz.ColIssueType: issueRel("issue_type_id"),
				authz.ColStatusCat: issueRel("status_category"), authz.ColAssignee: issueLink("issue_assignees", "user_id"),
				authz.ColLabel: issueLink("issue_labels", "label_id")}},
		{Entity: "project", Atom: "project.read", Table: "projects", Cols: map[authz.LogicalCol]ColSpec{
			authz.ColTeam: {Local: "team_id"}, authz.ColProject: {Local: "id"}}},
		{Entity: "customer", Atom: "customer.read", Table: "customers", OrgCol: "organization_id", L2: L2Self,
			Cols: map[authz.LogicalCol]ColSpec{authz.ColCustomer: {Local: "id"}}},
	}
	for _, s := range specs {
		if err := r.Add(s); err != nil {
			panic(err)
		}
	}
	return r
}
