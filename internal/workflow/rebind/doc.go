// Package rebind is the workflow rebind of F06 (F06-08): ProposeStatusMapping for the mapping dialog, the job workflow.rebind_run that
// moves the issues of one (team, issue type) onto the statuses of the new workflow, and the atomic switch of the binding with its last batch
// (RULE-29).
//
// Row files to package files: plan.go = service_propose.go and types.go; job.go = service_run.go, service_step.go and service_events.go.
// Database reads and writes: repo_statuses.go, repo_batch.go, repo_switch.go.
//
// OPEN (needs units that are not merged): the issue write path has no SystemMoveStatus port yet (F04), so Mover has no production
// implementation and the job cannot be registered; and the status guard (F06-41, statuslock) still requires statuses.workflow_id to equal
// the bound workflow, so a move onto the new workflow while the binding is old is refused until the dual-validity window lands.
package rebind
