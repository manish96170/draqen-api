package events

import "errors"

// ErrRoleContract: the database roles do not meet the contract of the relay and the consumer runtime. Both refuse to start (DEC-1, R2-O7:
// the system role claims workspace ids and lifecycle columns only, tenant rows are read and marked as draqen_app under the workspace context).
var ErrRoleContract = errors.New("events: database roles do not meet the relay role contract")

// RelayContract documents the grants the roles migration (U58) must create. CheckRoleContract verifies them on a system-role connection, and
// the migration's own test must call it on the real roles (a skipped test is "not done"):
//
//	draqen_system  SELECT (id, created_at, workspace_id, sync_id, seq, type, ordering_key, topics, relayed_at, attempts, next_attempt_at) ON outbox;
//	               NOT envelope, NOT payload_ref; UPDATE (relayed_at, attempts, next_attempt_at) ON outbox; INSERT on the columns of an instance alert row
//	               (workspace_id NULL); policies ON outbox TO draqen_system for SELECT, UPDATE and INSERT; SELECT, INSERT, UPDATE ON outbox_relay_state;
//	               SELECT, INSERT ON consumer_inbox (rows with workspace_id NULL) with policies; INSERT ON jobs;
//	               EXECUTE ON FUNCTION ops.system_outbox_envelope(uuid, timestamptz): SECURITY DEFINER, SET search_path = pg_catalog, pg_temp, body
//	               exactly envelopeBody, owner neither the system role nor draqen_app, no EXECUTE for PUBLIC or draqen_app; every UPDATE, INSERT and
//	               DELETE policy (any policy on consumer_inbox) that applies to the system role is exactly USING / WITH CHECK (workspace_id IS NULL);
//	               no DELETE or TRUNCATE on outbox and consumer_inbox, no direct privilege on their partitions; the system role is not a member of
//	               draqen_app, has no BYPASSRLS, is not a superuser
//	draqen_app     no DELETE or TRUNCATE, no direct privilege on partitions; SELECT (the columns above and envelope), UPDATE (relayed_at, attempts, next_attempt_at) ON outbox under ws_isolation;
//	               SELECT, INSERT ON consumer_inbox; INSERT ON jobs
//	outbox, consumer_inbox  ENABLE and FORCE ROW LEVEL SECURITY
const RelayContract = "see the doc comment"

// envelopeBody is the exact (whitespace-normalized) body of ops.system_outbox_envelope the contract accepts; with the pinned search_path it
// cannot be redirected, and its predicate is what keeps tenant envelopes out of the system role.
const envelopeBody = "SELECT envelope FROM public.outbox WHERE id = p_id AND created_at = p_at AND workspace_id IS NULL"

// wsIsolation is a pattern for the deparsed expression of the migration's ws_isolation policy (PUBLIC, ALL), the only other expression a policy
// may have: the workspace column compared with a setting. It is matched against pg_policies text only; the GUC itself is handled by platform/db.
const wsIsolation = `^\(workspace_id = \(NULLIF\(\w+_setting\('[a-z_.]+'::text, true\), ''::text\)\)::uuid\)$`

const (
	metaCols   = "id,created_at,workspace_id,sync_id,seq,type,ordering_key,topics,relayed_at,attempts,next_attempt_at"
	markCols   = "relayed_at,attempts,next_attempt_at"
	secretCols = "envelope,payload_ref"
	alertCols  = "id,created_at,workspace_id,sync_id,seq,type,entity_type,entity_id,ordering_key,topics,envelope,idempotency_key"
	sys, app   = "", "draqen_app" // "" is the connected (system) role
)

// check is one row of the catalogue query: kind picks the test, role "" is the connected role, obj the table, function or role, priv the
// privilege (or the policy command), cols a comma list for column checks.
type check struct{ what, kind, role, obj, priv, cols string }

var contractChecks = []check{
	{"system role lacks SELECT on a metadata column of outbox", "col_all", sys, "outbox", "SELECT", metaCols},
	{"system role can SELECT envelope or payload_ref", "col_none", sys, "outbox", "SELECT", secretCols},
	{"system role lacks UPDATE on relayed_at, attempts or next_attempt_at", "col_all", sys, "outbox", "UPDATE", markCols},
	{"system role can UPDATE envelope", "col_none", sys, "outbox", "UPDATE", "envelope"},
	{"system role lacks INSERT on the instance alert columns of outbox", "col_all", sys, "outbox", "INSERT", alertCols},
	{"no SELECT policy of outbox for the system role", "policy", sys, "outbox", "SELECT", ""},
	{"no UPDATE policy of outbox for the system role", "policy", sys, "outbox", "UPDATE", ""},
	{"no INSERT policy of outbox for the system role", "policy", sys, "outbox", "INSERT", ""},
	{"system role lacks SELECT on outbox_relay_state", "table", sys, "outbox_relay_state", "SELECT", ""},
	{"system role lacks INSERT on outbox_relay_state", "table", sys, "outbox_relay_state", "INSERT", ""},
	{"system role lacks UPDATE on outbox_relay_state", "table", sys, "outbox_relay_state", "UPDATE", ""},
	{"system role lacks SELECT on consumer_inbox", "table", sys, "consumer_inbox", "SELECT", ""},
	{"system role lacks INSERT on consumer_inbox", "table", sys, "consumer_inbox", "INSERT", ""},
	{"no SELECT policy of consumer_inbox for the system role", "policy", sys, "consumer_inbox", "SELECT", ""},
	{"no INSERT policy of consumer_inbox for the system role", "policy", sys, "consumer_inbox", "INSERT", ""},
	{"system role lacks INSERT on jobs", "table", sys, "jobs", "INSERT", ""},
	{"ops.system_outbox_envelope(uuid, timestamptz) is missing, not SECURITY DEFINER or not executable by the system role", "definer", sys, "ops.system_outbox_envelope(uuid, timestamptz)", "", ""},
	{"ops.system_outbox_envelope differs from the contract (body, owner, search_path or EXECUTE grants)", "definer_exact", sys, "ops.system_outbox_envelope(uuid, timestamptz)", "", envelopeBody},
	{"a policy of outbox that applies to the system role is not limited to workspace_id IS NULL for UPDATE, INSERT or DELETE", "policy_null", sys, "outbox", "UPDATE,INSERT,DELETE", wsIsolation},
	{"a policy of consumer_inbox that applies to the system role is not limited to workspace_id IS NULL", "policy_null", sys, "consumer_inbox", "SELECT,UPDATE,INSERT,DELETE", wsIsolation},
	{"system role can DELETE or TRUNCATE outbox or consumer_inbox", "table_none", sys, "outbox", "DELETE,TRUNCATE", ""},
	{"system role can DELETE or TRUNCATE consumer_inbox", "table_none", sys, "consumer_inbox", "DELETE,TRUNCATE", ""},
	{"draqen_app can DELETE or TRUNCATE outbox or consumer_inbox", "table_none", app, "outbox", "DELETE,TRUNCATE", ""},
	{"draqen_app can DELETE or TRUNCATE consumer_inbox", "table_none", app, "consumer_inbox", "DELETE,TRUNCATE", ""},
	{"the system role or draqen_app has direct privileges on a partition of outbox", "partitions", sys, "outbox", "", ""},
	{"the system role or draqen_app has direct privileges on a partition of consumer_inbox", "partitions", sys, "consumer_inbox", "", ""},
	{"system role is a member of draqen_app", "not_member", sys, "draqen_app", "", ""},
	{"system role is a superuser or has BYPASSRLS", "no_bypass", sys, "", "", ""},
	{"draqen_app lacks SELECT on outbox columns", "col_all", app, "outbox", "SELECT", metaCols + ",envelope"},
	{"draqen_app lacks UPDATE on relayed_at, attempts or next_attempt_at", "col_all", app, "outbox", "UPDATE", markCols},
	{"draqen_app lacks SELECT on consumer_inbox", "table", app, "consumer_inbox", "SELECT", ""},
	{"draqen_app lacks INSERT on consumer_inbox", "table", app, "consumer_inbox", "INSERT", ""},
	{"draqen_app lacks INSERT on jobs", "table", app, "jobs", "INSERT", ""},
	{"outbox does not ENABLE and FORCE row level security", "forced", sys, "outbox", "", ""},
	{"consumer_inbox does not ENABLE and FORCE row level security", "forced", sys, "consumer_inbox", "", ""},
}
