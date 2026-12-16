// Package teamtypes is the team-level configuration of F06-08: the team_issue_types binding (GET and PUT /v1/teams/{id}/issue-types, RULE-28
// to RULE-30) and the status visibility of a team (GET and PUT /v1/statuses/{id}/visibility, hidden statuses omitted per caller). Writes are
// immediate: rows, config.Bump(workflow), audit and events in one transaction (D-F06-4). A workflow change with issues needs a status
// mapping and runs as the job of internal/workflow/rebind.
//
// Row files to package files: teamtypes/*.go = service_get.go, service_put.go, service_plan.go, service_write.go, service_events.go (issue
// types) and service_vis_get.go, service_vis_put.go (status visibility, row file http/status_visibility.go); repo_*.go are the pgx reads and
// writes; the HTTP handlers are internal/workflow/http/handler_*.go.
package teamtypes
