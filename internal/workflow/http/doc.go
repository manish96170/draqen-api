// Package workflowhttp holds the HTTP handlers of F06-08: team issue types (getTeamIssueTypes, putTeamIssueTypes) and status visibility
// (getStatusVisibility, putStatusVisibility). Row files: team_issue_types_get.go = handler_team_issue_types_get.go, team_issue_types_put.go =
// handler_team_issue_types_put.go, status_visibility.go = handler_status_visibility_get.go and handler_status_visibility_put.go.
//
// Only the two status visibility operations are mounted (contract/workflow-visibility.yaml). The team issue types operations stay designed
// (contract/workflow.yaml): see Module. allowed_transitions.go (getAllowedTransitions) is not built: it needs the engine, which has no
// production gate evaluator and no transition mode source yet.
//
// F06-06 adds the workflow operations. Row files to package files: list_workflows.go and create_workflow.go are not built (see
// LifecycleModule); get_workflow.go = handler_workflow_get.go; patch_workflow.go = handler_workflow_patch.go with service_patch_direct.go and
// service_ops.go; validate_workflow.go = handler_workflow_validate.go; publish_workflow.go = handler_workflow_publish.go with errors_publish.go;
// discard_draft.go = handler_draft_discard.go; archive_workflow.go and restore = handler_workflow_archive.go, handler_workflow_restore.go;
// versions.go (list) is not built; restore_version.go = handler_version_restore.go; status_mapping.go = handler_status_mapping.go;
// gate_types.go = handler_gate_types.go; routes.go = module_lifecycle.go (routes are generated from the contract fragments).
package workflowhttp
