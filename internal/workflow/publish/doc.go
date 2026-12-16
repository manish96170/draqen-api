// Package publish is the workflow publish applier of F06 (F06-05): the config.Domain plug-in "workflow" (Snapshot, Validate, Apply), the
// exported publish, versions and restore service, and the facts that feed the pure validation of internal/workflow/validate.
//
// Row files to package files: domain.go = service_domain.go; apply_statuses.go, apply_transitions.go, apply_gates.go = repo_write_status.go,
// repo_write_trans.go, repo_write_gate.go (rows) driven by service_apply.go; apply_sla.go = service_sla.go (the SLA port is owned here, the
// adapter is F06-16); events.go = service_events.go (+ service_events_status.go); restore.go = service_restore.go.
//
// One publish is one transaction: the engine inserts the version, bumps the workflow epoch and calls Apply; any error rolls everything back,
// the SLA write-through included, and the draft stays open (RULE-56). Statements follow the lock order of data-model/02 3.1: workflow and
// status rows (step 2), the other workflow rows, the SLA hook and the recompute job (step 5), then the events with their audit rows (step 6).
package publish
