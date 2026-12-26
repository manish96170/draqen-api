package contract

import (
	"reflect"
	"testing"
)

// The reading of the conditional multi-atom operations of workflow, fields, issue-views and issue-detail
// (PASTE-LOG/workflow.md, fields.md, issue-views.md, issue-detail.md, owner decision A3, 2026-12-11).
func TestSweepCConditionalAtomsModes(t *testing.T) {
	wants := map[string]map[string][]any{
		"workflow.yaml": {
			"putTeamIssueTypes": {"issue_type.enable", "team.settings.workflow.edit"},
		},
		"workflow-lifecycle.yaml": {"patchWorkflowDraft": {"workflow.edit", "workflow.transitions.edit", "gate.manage", "sla.policy.manage"}},
		"fields-defs.yaml":        {"createField": {"field.definition.manage", "role_field.manage"}},
		"issue-views.yaml":        {"reorderIssues": {"issue.update", "issue.transition", "field.<key>.edit"}, "getTeamIssueTabs": {"issue.read", "issue.triage", "servicedesk.read"}},
		"issue-detail.yaml": {
			"putIssueContent":      {"issue.update", "field.<key>.edit"},
			"restoreTextVersion":   {"issue.description_history.restore", "field.<key>.edit"},
			"listComments":         {"comment.read.external", "comment.read.internal"},
			"createComment":        {"comment.create.external", "comment.create.internal", "comment.inline.create"},
			"listReplies":          {"comment.read.external", "comment.read.internal"},
			"getComment":           {"comment.read.external", "comment.read.internal"},
			"updateComment":        {"comment.edit", "comment.visibility.change"},
			"getFile":              {"attachment.read", "attachment.read.internal"},
			"listAttachments":      {"attachment.read", "attachment.read.internal"},
			"convertChecklistItem": {"issue.checklist.manage", "issue.create"},
			"listWorklogs":         {"worklog.read", "worklog.read.customer"},
			"createWorklog":        {"worklog.create", "worklog.visibility.set"},
			"updateWorklog":        {"worklog.edit", "worklog.visibility.set"},
		},
	}
	for file, ops := range wants {
		seen := map[string]bool{}
		for p, item := range load(t, file)["paths"].(map[string]any) {
			for _, m := range httpMethods {
				op, ok := item.(map[string]any)[m].(map[string]any)
				if !ok {
					continue
				}
				id, _ := op["operationId"].(string)
				atoms, ok := ops[id]
				if !ok {
					continue
				}
				seen[id] = true
				if perms, _ := op["x-permissions"].([]any); !reflect.DeepEqual(perms, atoms) {
					t.Errorf("%s %s %s: atoms %v, want %v", file, m, p, perms, atoms)
				}
				if mode, _ := op["x-permissions-mode"].(string); mode != "all" {
					t.Errorf("%s %s: mode %q, want all", file, id, mode)
				}
			}
		}
		for id := range ops {
			if !seen[id] {
				t.Errorf("%s: operation %s not found", file, id)
			}
		}
	}
}
