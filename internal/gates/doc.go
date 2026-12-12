// Package gates is the gate registry and evaluator of F06 (F06-02). The issue write path and workflow.Engine.CheckChange call Evaluator inside
// the write transaction; EmitFailedDetached runs after the rollback. No handlers live here.
//
// Owner feature: F06 (docs/features/F06-*.md). Contract: contract/workflow.yaml.
// Public interface: ports.go (other modules call only this; never another module's repo).
// File naming: handler_<op>.go (<= 80 lines), service_<op>.go, repo_<op>.go, <op>_test.go.
//
// Row files to package files: registry.go = service_registry.go (+ service_type_comment.go, service_type_pr.go); evaluator.go = service_evaluate.go
// (+ service_policy.go); select.go = service_select.go; override.go = service_override.go; detached_event.go = service_failed_event.go; the
// database reads are repo_loader.go and repo_selfcheck.go.
package gates
