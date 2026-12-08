package registry

import "github.com/manish96170/draqen-api/internal/rules/smart"

const (
	safe     = smart.CustomerSafe
	internal = smart.Internal
)

func leaves(ns string, taint smart.Taint, typ string, names ...string) []Leaf {
	out := make([]Leaf, len(names))
	for i, n := range names {
		out[i] = Leaf{Path: ns + "." + n, Type: typ, Taint: taint}
	}
	return out
}

func join(parts ...[]Leaf) []Leaf {
	var out []Leaf
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// issueLeaves: internal are description_text, assignee.email, roles.*, customer.tier and custom.* (F18 8.5; custom fields may be
// hidden from customers and the registry cannot know per field, so it fails closed).
func issueLeaves() []Leaf {
	return join(
		leaves("issue", safe, "string", "id", "key", "title", "priority_name", "labels_text", "url", "status.id", "status.name", "status.category",
			"assignee.id", "assignee.name", "reporter.id", "reporter.name", "team.id", "team.key", "team.name", "project.name", "type.name",
			"parent.key", "parent.title", "customer.name", "sla.*.state"),
		leaves("issue", safe, "integer", "number", "priority", "estimate"),
		leaves("issue", safe, "timestamp", "created_at", "updated_at", "due_date", "sla.*.due_at"),
		leaves("issue", safe, "list", "assignees", "labels"),
		leaves("issue", safe, "string", "assignees[]", "labels[]"),
		leaves("issue", internal, "string", "description_text", "assignee.email", "customer.tier", "roles.*.id", "roles.*.name"),
		leaves("issue", internal, "any", "custom.*"),
	)
}

func triggerLeaves() []Leaf {
	return join(
		leaves("trigger", safe, "string", "event.type", "comment.visibility", "comment.author.name", "from.status.id", "from.status.name", "from.status.category",
			"to.status.id", "to.status.name", "to.status.category", "git.pr.url", "git.pr.repo", "git.pr.state", "sla.kind", "schedule.window"),
		leaves("trigger", safe, "integer", "git.pr.number", "sla.pct"),
		leaves("trigger", safe, "timestamp", "sla.due_at", "schedule.fired_at"),
		leaves("trigger", internal, "string", "comment.body", "git.pr.title", "git.pr.branch", "git.pr.base", "git.pr.author"),
		leaves("trigger", internal, "any", "from.**", "to.**", "webhook.body.**"),
	)
}

// defaultNamespaces is the NamespaceRegistry of F18 8.5, in the order of the doc table.
func defaultNamespaces() []NamespaceSpec {
	ns := func(name string, templatesOnly bool, l []Leaf) NamespaceSpec {
		return NamespaceSpec{Name: name, LabelKey: "rules.namespace." + name, TemplatesOnly: templatesOnly, Leaves: l}
	}
	return []NamespaceSpec{
		ns("issue", false, issueLeaves()),
		ns("trigger", false, triggerLeaves()),
		ns("actor", false, leaves("actor", safe, "string", "name", "id", "type")),
		ns("rule", false, join(leaves("rule", safe, "string", "id", "run_id"), leaves("rule", safe, "integer", "chain.depth"), leaves("rule", internal, "string", "name", "owner.name"))),
		ns("workspace", false, leaves("workspace", safe, "string", "name", "url")),
		ns("now", false, []Leaf{{Path: "now", Type: "timestamp", Taint: safe}}),
		ns("vars", false, leaves("vars", internal, "any", "**")),
		ns("step", false, join(leaves("step", safe, "string", "*.result.issue.key", "*.result.issue.id", "*.result.url"), leaves("step", safe, "integer", "*.result.status"),
			leaves("step", internal, "any", "*.result.**"))),
		ns("param", true, leaves("param", safe, "any", "*")),
	}
}
