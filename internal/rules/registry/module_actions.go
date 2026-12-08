package registry

func act(id string) ActionSpec {
	return ActionSpec{ID: id, LabelKey: "rules.action." + id, Phase: PhaseLaunch, Kind: "rule"}
}

// defaultActions is the action registry v1 of F18 (the skeleton; params schemas come with F18-11 and F18-12).
// notify needs entitlement chat_integrations only for its slack and teams channels, which the validator checks per step.
func defaultActions() []ActionSpec {
	ids := []string{"issue.set_fields", "issue.comment.add", "notify", "webhook.call", "issue.create", "issue.cascade", "issue.label.add", "issue.label.remove", "run_macro"}
	out := make([]ActionSpec, len(ids))
	for i, id := range ids {
		out[i] = act(id)
	}
	return out
}

// defaultFilters are the smart-value filters of F18 8.5.
func defaultFilters() []string {
	return []string{"default", "required", "upper", "lower", "truncate", "trim", "join", "first", "last", "size", "date", "plus_duration", "urlencode", "json", "slack_escape", "html_escape", "markdown_escape"}
}
