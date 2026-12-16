// Package workflowhttp holds the HTTP handlers of F06-08: team issue types (getTeamIssueTypes, putTeamIssueTypes) and status visibility
// (getStatusVisibility, putStatusVisibility). Row files: team_issue_types_get.go = handler_team_issue_types_get.go, team_issue_types_put.go =
// handler_team_issue_types_put.go, status_visibility.go = handler_status_visibility_get.go and handler_status_visibility_put.go.
//
// Only the two status visibility operations are mounted (contract/workflow-visibility.yaml). The team issue types operations stay designed
// (contract/workflow.yaml): see Module. allowed_transitions.go (getAllowedTransitions) is not built: it needs the engine, which has no
// production gate evaluator and no transition mode source yet.
package workflowhttp
