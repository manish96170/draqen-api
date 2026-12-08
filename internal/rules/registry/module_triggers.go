package registry

import "github.com/manish96170/draqen-api/internal/rules"

func uuidF(k string) FilterField { return FilterField{Key: k, Type: "uuid"} }
func textF(k string) FilterField { return FilterField{Key: k, Type: "string"} }
func enumF(k string, v ...string) FilterField {
	return FilterField{Key: k, Type: "enum", Values: v}
}

func trig(id rules.TriggerType, events []string, extra []string, entitlement string, filters ...FilterField) TriggerSpec {
	return TriggerSpec{ID: string(id), LabelKey: "rules.trigger." + string(id), Phase: PhaseLaunch, Events: events, SubjectType: "issue",
		Namespaces: append([]string{"issue", "actor", "rule", "workspace", "now", "trigger.event"}, extra...), Filters: filters, Entitlement: entitlement}
}

// defaultTriggers are the ten triggers of F18 (catalogs/events.md 4.3), in the order of the contract enum.
func defaultTriggers() []TriggerSpec {
	sources := enumF("source", "ui", "api", "email", "slack", "teams", "portal", "git", "rule", "import", "sync", "convert", "template", "macro")
	via := enumF("via", "manual", "gate_prompt", "drag", "bulk", "rule", "git", "macro", "triage", "duplicate", "import", "customer_reopen")
	return []TriggerSpec{
		trig(rules.TriggerIssueCreated, []string{"issue.created"}, nil, "", uuidF("team"), uuidF("type"), sources, uuidF("project")),
		trig(rules.TriggerIssueUpdated, []string{"issue.updated", "issue.moved", "issue_relation.created", "attachment.created", "git_link.created", "issue.triage_accepted"}, nil, "", textF("changed")),
		trig(rules.TriggerIssueStatusChanged, []string{"issue.status_changed", "issue.completed", "issue.canceled", "issue.reopened", "issue.triage_declined", "issue.duplicate_marked"},
			[]string{"trigger.from", "trigger.to"}, "", uuidF("from_status"), textF("from_category"), uuidF("to_status"), textF("to_category"), via),
		trig(rules.TriggerIssueFieldChanged, []string{"issue.priority_changed", "issue.assignee_added", "issue.assignee_removed", "issue.primary_assignee_changed", "issue.label_added", "issue.label_removed",
			"issue.component_added", "issue.component_removed", "issue.project_changed", "issue.milestone_changed", "issue.cycle_changed", "issue.parent_changed", "issue.type_changed", "issue.estimate_changed",
			"issue.due_date_changed", "issue.field_changed", "issue.customer_changed", "issue.title_changed", "issue.content_changed", "issue.resolution_changed", "worklog.created", "issue.reporter_changed"},
			[]string{"trigger.from", "trigger.to"}, "", textF("field"), FilterField{Key: "from", Type: "any"}, FilterField{Key: "to", Type: "any"}),
		trig(rules.TriggerCommentAdded, []string{"comment.created"}, []string{"trigger.comment"}, "",
			enumF("visibility", "internal", "external"), enumF("author_member_type", "customer", "staff", "app"), textF("source")),
		trig(rules.TriggerSchedule, []string{"rule_schedule.fired", "rule_delay.fired"}, []string{"trigger.schedule"}, ""),
		trig(rules.TriggerSLAWarning, []string{"issue_sla.at_risk", "issue_sla.escalation_triggered"}, []string{"trigger.sla"}, "", textF("kind"), FilterField{Key: "pct_step", Type: "integer"}),
		trig(rules.TriggerSLABreached, []string{"issue_sla.breached"}, []string{"trigger.sla"}, "", textF("kind")),
		trig(rules.TriggerGitPREvent, []string{"git_pr.opened", "git_pr.ready_for_review", "git_pr.review_submitted", "git_pr.checks_changed", "git_pr.merged", "git_pr.closed", "git_pr.reopened"},
			[]string{"trigger.git"}, "integrations_git",
			enumF("pr_event", "opened", "ready_for_review", "review_submitted", "checks_changed", "merged", "closed", "reopened"), textF("repo"), textF("base_branch")),
		trig(rules.TriggerIncomingWebhook, []string{"webhook_in.received"}, []string{"trigger.webhook", "vars"}, "", uuidF("endpoint")),
	}
}
