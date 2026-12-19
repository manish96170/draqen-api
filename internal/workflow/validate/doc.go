// Package validate is the workflow draft validation of F06 (F06-04): the codes of data-model 03 3.32 (workflow) and RULE-1, 2, 11, 12 and 27.
//
// Run is pure: everything it needs from the database or other modules arrives in Facts, so every code has a table test. Strict reachability
// shares the runtime semantics of internal/workflow/engine by building an engine.Snapshot of the draft and walking it with Snapshot.Exact and
// Snapshot.Wildcard, the same lookups CheckChange makes (RULE-8, RULE-9: disabled edges are not loaded).
//
// Row files to package files: validate.go = service_run.go; statuses.go = service_statuses.go; reach.go = service_reach.go; gates.go =
// service_gates.go; refs.go = service_removed.go (+ service_acl.go for RULE-11). The result shape is types.go; ToConfig adapts it to
// config.Validation for the publish unit (F06-05).
package validate
