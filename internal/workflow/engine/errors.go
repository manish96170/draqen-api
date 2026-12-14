package engine

import "errors"

var (
	// ErrTypeNotEnabled: the (team, issue type) has no enabled team_issue_types row (RULE-28, 422 not_enabled_in_team).
	ErrTypeNotEnabled = errors.New("workflow: issue type is not enabled in the team")
	// ErrNoDefaultStatus: the workflow has no live default status (publish validation should have stopped it).
	ErrNoDefaultStatus = errors.New("workflow: workflow has no default status")
	// ErrWorkflowNotFound: a bound workflow has no live statuses or does not exist.
	ErrWorkflowNotFound = errors.New("workflow: workflow not found")
	// ErrNoWorkspace: neither the transaction nor the actor names a workspace.
	ErrNoWorkspace = errors.New("workflow: no workspace in the context")
	// ErrNoInheritResolver: PgHoldings was built without a team.inherit.access resolver (use NewPgHoldings).
	ErrNoInheritResolver = errors.New("workflow: holdings need a team.inherit.access resolver")
	// ErrBadDeps: New was given a nil required port.
	ErrBadDeps = errors.New("workflow: engine needs a repo, epochs, mode source, holdings reader and gate evaluator")
)
