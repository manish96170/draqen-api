package events

import (
	"crypto/md5" //nolint:gosec // G501: md5 is a content fingerprint of a fixture, not a security control
	"errors"
	"fmt"
)

// ErrRoleContract: the database roles do not meet the contract of the relay and the consumer runtime. Both refuse to start (DEC-1, R2-O7:
// the system role claims workspace ids and lifecycle columns and marks relayed rows; tenant envelopes are read through a definer function).
var ErrRoleContract = errors.New("events: database roles do not meet the relay role contract")

// RelayContract documents the grants the roles migrations (U58, 500 and 520) must create. CheckRoleContract verifies them on a system-role connection, and
// the migration's own test must call it on the real roles (a skipped test is "not done"). Owner decision D4: the system role marks, the tenant role
// has no direct access to outbox or consumer_inbox, and tenant envelopes and inbox claims go through definer functions bound to the workspace context:
//
//	draqen_system  SELECT (id, created_at, workspace_id, sync_id, seq, type, ordering_key, topics, relayed_at, attempts, next_attempt_at) ON outbox;
//	               NOT envelope, NOT payload_ref; UPDATE (relayed_at, attempts, next_attempt_at) ON outbox and no other column, for rows of every workspace
//	               (the relay marks); INSERT on the columns of an instance alert row (workspace_id NULL); policies ON outbox TO draqen_system for SELECT,
//	               UPDATE and INSERT; SELECT, INSERT, UPDATE ON outbox_relay_state; SELECT, INSERT ON consumer_inbox (rows with workspace_id NULL) with
//	               policies; INSERT ON jobs; EXECUTE ON FUNCTION ops.system_outbox_envelope(uuid, timestamptz): SECURITY DEFINER, SET search_path =
//	               pg_catalog, pg_temp, body exactly envelopeBody, owner neither the system role nor draqen_app, no EXECUTE for PUBLIC or draqen_app; every
//	               INSERT and DELETE policy of outbox and every policy of consumer_inbox that applies to the system role is exactly USING / WITH CHECK
//	               (workspace_id IS NULL); no DELETE or TRUNCATE on outbox and consumer_inbox; the system role is not a member of draqen_app, has no
//	               BYPASSRLS, is not a superuser
//	draqen_app     INSERT ON outbox and jobs; no DELETE or TRUNCATE; NO privilege of any kind on a column of outbox other than INSERT, and none on
//	               consumer_inbox; EXECUTE ON FUNCTION ops.read_outbox_envelope(uuid, timestamptz) and ops.claim_consumer_inbox(text, uuid): SECURITY
//	               DEFINER, SET search_path = pg_catalog, pg_temp, owner neither role, no EXECUTE for PUBLIC or the system role
//	partitions     of outbox and consumer_inbox carry the grants of their parent (U29 M08) because each has ENABLE and FORCE ROW LEVEL SECURITY and no
//	               policy of its own: a direct access reaches no row
//	outbox, consumer_inbox  ENABLE and FORCE ROW LEVEL SECURITY
const RelayContract = "see the doc comment"

// envelopeBody is the exact (whitespace-normalized) body of ops.system_outbox_envelope the contract accepts; with the pinned search_path it
// cannot be redirected, and its predicate is what keeps tenant envelopes out of the system role.
const envelopeBody = "SELECT envelope FROM public.outbox WHERE id = p_id AND created_at = p_at AND workspace_id IS NULL"

// Body fingerprints: md5 of the function body with whitespace collapsed (the checks compare the same normalization in SQL). A body that is changed on
// purpose updates its constant here in the same commit and says why; a changed body without it refuses the relay and the dispatcher.
var envelopeMD5 = fmt.Sprintf("%x", md5.Sum([]byte(envelopeBody))) //nolint:gosec // G401: md5 is a content fingerprint of a fixture, not a security control

const (
	readEnvelopeMD5 = "ae4e67754b2553518beb5e239685e5ee" // ops.read_outbox_envelope: row of the context workspace only
	claimInboxMD5   = "22049b076ce3338eca1d92b177276f5c" // ops.claim_consumer_inbox: lock, 48 h check (U85, migration 650), insert for the context workspace
	// Transition (U85, proposal awaiting owner): the 24 h body of migration 520 stays accepted so that a binary released before migration 650, and
	// a rollback of that migration, still start. It is removed in the release that ships the contract migration
	// of the window (*_consumer_inbox_window.contract.sql); TestPreviousClaimBodyExpires fails while both exist. Only these two reviewed bodies pass.
	claimInboxMD5Prev = "327a8531471dd5c439d7888da9fa514f"
	claimInboxPins    = claimInboxMD5 + "," + claimInboxMD5Prev
	// the deparsed predicate of policy definer_tenant_envelope (a pattern, anchored): the row's workspace is the workspace of the context setting
	tenantPolicyExpr = `^\(workspace_id = \(NULLIF\(current_setting\('app[.]workspace_id'::text, true\), ''::text\)\)::uuid\)$`
)

// wsIsolation is a pattern for the deparsed expression of the migration's ws_isolation policy (PUBLIC, ALL), the only other expression a policy
// may have: the workspace column compared with a setting. It is matched against pg_policies text only; the GUC itself is handled by platform/db.
const wsIsolation = `^\(workspace_id = \(NULLIF\(\w+_setting\('[a-z_.]+'::text, true\), ''::text\)\)::uuid\)$`

const (
	metaCols   = "id,created_at,workspace_id,sync_id,seq,type,ordering_key,topics,relayed_at,attempts,next_attempt_at"
	markCols   = "relayed_at,attempts,next_attempt_at"
	secretCols = "envelope,payload_ref"
	otherCols  = "id,created_at,workspace_id,sync_id,seq,type,entity_type,entity_id,ordering_key,topics,envelope,payload_ref,idempotency_key"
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
	{"system role can UPDATE a column of outbox other than the three relay-mark columns", "col_none", sys, "outbox", "UPDATE", otherCols},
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
	{"ops.system_outbox_envelope(uuid, timestamptz) is missing or differs from the contract (body, owner, search_path or EXECUTE grants)", "definer_pin", sys, "ops.system_outbox_envelope(uuid, timestamptz)", envelopeMD5, ""},
	{"a policy of outbox that applies to the system role is not limited to workspace_id IS NULL for INSERT or DELETE", "policy_null", sys, "outbox", "INSERT,DELETE", wsIsolation},
	{"a policy of consumer_inbox that applies to the system role is not limited to workspace_id IS NULL", "policy_null", sys, "consumer_inbox", "SELECT,UPDATE,INSERT,DELETE", wsIsolation},
	{"system role can DELETE or TRUNCATE outbox or consumer_inbox", "table_none", sys, "outbox", "DELETE,TRUNCATE", ""},
	{"system role can DELETE or TRUNCATE consumer_inbox", "table_none", sys, "consumer_inbox", "DELETE,TRUNCATE", ""},
	{"draqen_app can DELETE or TRUNCATE outbox or consumer_inbox", "table_none", app, "outbox", "DELETE,TRUNCATE", ""},
	{"draqen_app can DELETE or TRUNCATE consumer_inbox", "table_none", app, "consumer_inbox", "DELETE,TRUNCATE", ""},
	{"a partition of outbox lacks FORCE ROW LEVEL SECURITY or has a policy of its own", "partitions_closed", sys, "outbox", "", ""},
	{"a partition of consumer_inbox lacks FORCE ROW LEVEL SECURITY or has a policy of its own", "partitions_closed", sys, "consumer_inbox", "", ""},
	{"system role is a member of draqen_app", "not_member", sys, "draqen_app", "", ""},
	{"system role is a superuser or has BYPASSRLS", "no_bypass", sys, "", "", ""},
	{"draqen_app has a SELECT, UPDATE or REFERENCES privilege on outbox", "any_none", app, "outbox", "SELECT,UPDATE,REFERENCES", ""},
	{"draqen_app has a privilege on consumer_inbox", "any_none", app, "consumer_inbox", "SELECT,INSERT,UPDATE,REFERENCES", ""},
	{"ops.read_outbox_envelope(uuid, timestamptz) is missing or differs from the contract (body, owner, search_path or EXECUTE grants)", "definer_pin", app, "ops.read_outbox_envelope(uuid, timestamptz)", readEnvelopeMD5, ""},
	{"consumer_inbox has no RESTRICTIVE nil-only policy for the system role on SELECT", "restrictive_pin", sys, "consumer_inbox", "SELECT", "all"},
	{"consumer_inbox has no RESTRICTIVE nil-only policy for the system role on INSERT", "restrictive_pin", sys, "consumer_inbox", "INSERT", "all"},
	{"consumer_inbox has no RESTRICTIVE nil-only policy for the system role on UPDATE", "restrictive_pin", sys, "consumer_inbox", "UPDATE", "all"},
	{"consumer_inbox has no RESTRICTIVE nil-only policy for the system role on DELETE", "restrictive_pin", sys, "consumer_inbox", "DELETE", "all"},
	{"outbox has no RESTRICTIVE nil-only policy exactly FOR INSERT for the system role", "restrictive_pin", sys, "outbox", "INSERT", ""},
	{"outbox has a RESTRICTIVE policy for SELECT, UPDATE, DELETE or ALL that applies to the system role (it hides tenant rows from the relay and the lag query)", "no_restrictive_read", sys, "outbox", "", ""},
	{"a policy of consumer_inbox applies to draqen_definer by name", "no_policy_for", sys, "consumer_inbox", "draqen_definer", ""},
	{"a PUBLIC policy of outbox is not the ws_isolation policy", "public_ws_only", sys, "outbox", "", wsIsolation},
	{"a PUBLIC policy of consumer_inbox is not the ws_isolation policy", "public_ws_only", sys, "consumer_inbox", "", wsIsolation},
	{"policy definer_tenant_envelope of outbox is missing or its expression differs", "policy_expr", sys, "outbox", "definer_tenant_envelope", tenantPolicyExpr},
	{"ops.claim_consumer_inbox(text, uuid) is missing or differs from the contract (body, owner, search_path or EXECUTE grants)", "definer_pin", app, "ops.claim_consumer_inbox(text, uuid)", claimInboxPins, ""},
	{"draqen_app lacks INSERT on jobs", "table", app, "jobs", "INSERT", ""},
	{"outbox does not ENABLE and FORCE row level security", "forced", sys, "outbox", "", ""},
	{"consumer_inbox does not ENABLE and FORCE row level security", "forced", sys, "consumer_inbox", "", ""},
}
