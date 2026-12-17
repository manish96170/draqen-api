// Package lifecycle is the workflow row side of F06-06: read one workflow with its usage, live document and open draft, archive (RULE-30 guard)
// and restore it, discard its open draft, find the draft to validate, and list the gate type registry.
//
// Row files to package files: archive_workflow.go = service_archive.go and repo_workflow.go; get_workflow.go = service_get.go and repo_get.go;
// discard_draft.go = service_draft.go; gate_types.go = service_gate_types.go and repo_gate_types.go.
package lifecycle
