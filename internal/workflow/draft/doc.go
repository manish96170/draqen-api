// Package draft holds the workflow draft document of F06 (03 5.4, contract WorkflowDoc), the twelve typed ops of patchWorkflowDraft as pure
// functions (Apply) and the draft service that applies a batch of ops to the shared open draft with optimistic concurrency (F06-04).
//
// Row files to package files: ops.go = service_apply.go; ops_status.go = service_status.go (+ service_status_update.go); ops_transition.go =
// service_transition.go (+ service_bulk.go); ops_acl.go = service_acl.go; ops_gate.go = service_gate.go; ops_sla.go = service_sla.go;
// document.go = types.go + service_codec.go. Ordering keys: service_sort.go. The draft service is service_patch.go; reads of the live
// workflow tables are repo_live.go. The draft rows themselves are the platform config engine's (internal/platform/config).
//
// Identity of created objects: status.add is keyed by its case-insensitive name (unique in the model); transition.upsert by its endpoints (unique
// edge); gate.upsert without id gets UUIDv5(draft id, op index, canonical payload) (service_replay.go), never an identity inferred from its fields.
//
// Ops are pure: no clock, no database. Ids come from args or Env.NewID (UUIDv7). Idempotent ops: setters and removals converge; an add with a
// caller-supplied id that already holds the same content is a no-op, a different content under that id is workflow.id_in_use.
package draft
