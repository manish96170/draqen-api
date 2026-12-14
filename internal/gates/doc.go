// Package gates is the gate registry and evaluator of F06 (F06-02). The issue write path and workflow.Engine.CheckChange call Evaluator inside
// the write transaction; EmitFailedDetached runs after the rollback. No handlers live here.
//
// Caller contract: Service.Evaluate(ctx, tx, change) takes the caller's issue transaction, judges the change and stages gate.overridden,
// gate.bypassed and gate.bypass_recorded (security audit) in that same tx before it returns; the Outcome it returns has no unstaged state, and
// the planner is unexported, so an applied override or bypass cannot exist without its audit rows. Call it inside the write transaction and roll
// back on any error or when Outcome.Failures is not empty (Outcome.Err maps a non-interactive failure to an error). Service.Preview is the only
// dry run: no tx, nothing staged, override and bypass are never applied. After a rollback call Reporter.AfterRollback / EmitFailedDetached.
//
// Caller contract, Change.Before: on an update the issue write path (F04) sets Change.Before to the field values before the PATCH, in the shape of
// Change.After (nil on create), and Change.Changed to the field keys the payload explicitly includes (even null or empty). Both must be supplied together;
// (keys: built-in aliases and slugs are normalised by fieldcfg; custom fields may be given by field id as in the F04 custom object, or by slug, because fieldcfg resolves ids through its loaded definitions; an unresolvable custom id makes the update strict);
// if either is nil on an update the check is strict (fail closed), and a placeholder Before without Changed is not trusted. Without them the F06b requirement check cannot tell a cleared always field from a legacy empty one and reports every empty one.
//
// Owner feature: F06 (docs/features/F06-*.md). Contract: contract/workflow.yaml.
// Public interface: ports.go (other modules call only this; never another module's repo).
// File naming: handler_<op>.go (<= 80 lines), service_<op>.go, repo_<op>.go, <op>_test.go.
//
// Row files to package files: registry.go = service_registry.go (+ service_type_comment.go, service_type_pr.go); evaluator.go = service_evaluate.go
// (+ service_policy.go); select.go = service_select.go; override.go = service_override.go; detached_event.go = service_failed_event.go; the
// database reads are repo_loader.go and repo_selfcheck.go.
package gates
