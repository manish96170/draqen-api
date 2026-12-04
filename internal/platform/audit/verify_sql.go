package audit

// The one statement that reads audit_payloads: the verifier's, as the caller's role. The sealer files never name that table (a test checks).
const qPayloads = `SELECT id, created_at, actor_label, target_label, host(ip), user_agent, (before IS NOT NULL OR after IS NOT NULL), erased_at
FROM audit_payloads WHERE workspace_id = $1 AND id = ANY($2)`
