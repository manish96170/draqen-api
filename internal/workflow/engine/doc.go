// Package engine is the workflow engine of F06 (F06-03): workflow resolution for a (team, issue type), CheckChange for the issue write path,
// the transition ACL (AclReader) and the allowed moves of an actor. It composes internal/gates (the gate evaluator runs inside CheckChange).
//
// The feature doc names the package `workflow` in internal/workflow/engine; the Go package here is `engine`. The issue module declares its own
// Gates port (internal/issues/ports.go) with its own DTOs; the adapter between the two is wiring of F04, not part of this unit.
//
// Row files to package files: engine.go = service_engine.go; resolve.go = service_resolve.go; checkchange.go = service_checkchange.go
// (+ service_edge.go); allowedmoves.go = service_moves.go; acl.go = service_acl.go; visibility.go = service_hidden.go; cache.go = service_cache.go;
// the problem mapper is service_problem.go. Database reads: repo_workflow.go, repo_holdings.go, repo_epochs.go. mapping.go (ProposeStatusMapping)
// belongs to the rebind unit F06-08 and is not here.
//
// Caller contract: CheckChange runs inside the issue write transaction, takes FOR KEY SHARE on the target status row (lock-order step 2), and
// reads everything else from a process cache validated by config_epochs.workflow_epoch (read only here; publish bumps it). A denial or a gate
// failure is a ChangeDecision with Allowed=false, never an error; errors mean the check could not run and the caller rolls back.
package engine
