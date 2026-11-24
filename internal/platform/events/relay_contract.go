package events

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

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
//	               EXECUTE ON FUNCTION ops.system_outbox_envelope(uuid, timestamptz): SECURITY DEFINER, returns the envelope of an outbox row whose
//	               workspace_id IS NULL, nothing otherwise; not a member of draqen_app, no BYPASSRLS, not a superuser
//	draqen_app     SELECT (the columns above and envelope), UPDATE (relayed_at, attempts, next_attempt_at) ON outbox under ws_isolation;
//	               SELECT, INSERT ON consumer_inbox; INSERT ON jobs
//	outbox, consumer_inbox  ENABLE and FORCE ROW LEVEL SECURITY
const RelayContract = "see the doc comment"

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

const contractSQL = `SELECT c.what, CASE c.kind
 WHEN 'col_all' THEN coalesce((SELECT bool_and(has_column_privilege(coalesce(nullif(c.role, ''), current_user), c.obj, x, c.priv)) FROM unnest(string_to_array(c.cols, ',')) x), false)
 WHEN 'col_none' THEN NOT coalesce((SELECT bool_or(has_column_privilege(coalesce(nullif(c.role, ''), current_user), c.obj, x, c.priv)) FROM unnest(string_to_array(c.cols, ',')) x), true)
 WHEN 'table' THEN has_table_privilege(coalesce(nullif(c.role, ''), current_user), c.obj, c.priv)
 WHEN 'policy' THEN EXISTS (SELECT 1 FROM pg_policies WHERE tablename = c.obj AND current_user::text = ANY (roles::text[]) AND cmd IN ('ALL', c.priv))
 WHEN 'forced' THEN coalesce((SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid = c.obj::regclass), false)
 WHEN 'definer' THEN coalesce((SELECT has_function_privilege(current_user, p.oid, 'EXECUTE') AND p.prosecdef FROM pg_proc p WHERE p.oid = to_regprocedure(c.obj)), false)
 WHEN 'not_member' THEN NOT pg_has_role(current_user, c.obj, 'MEMBER')
 WHEN 'no_bypass' THEN NOT coalesce((SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user), true)
 ELSE false END
 FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::text[], $6::text[]) AS c(what, kind, role, obj, priv, cols)`

// CheckRoleContract runs on a connection of the system role and reports every violation of RelayContract, or nil. It reads the catalogue
// only and never touches event data. A catalogue read failure, or a missing answer for a check, is a violation (fail closed).
func CheckRoleContract(ctx context.Context, q db.Querier) error {
	cols := make([][]string, 6)
	for _, c := range contractChecks {
		for i, v := range []string{c.what, c.kind, c.role, c.obj, c.priv, c.cols} {
			cols[i] = append(cols[i], v)
		}
	}
	var bad []string
	answered := 0
	err := sqlRows(ctx, q, contractSQL, []any{cols[0], cols[1], cols[2], cols[3], cols[4], cols[5]}, func(r pgx.Rows) error {
		var what string
		var ok bool
		if e := r.Scan(&what, &ok); e != nil {
			return e
		}
		answered++
		if !ok {
			bad = append(bad, what)
		}
		return nil
	})
	if err != nil || answered != len(contractChecks) {
		return fmt.Errorf("%w: catalogue read failed (%T)", ErrRoleContract, err)
	}
	if len(bad) > 0 {
		return fmt.Errorf("%w: %s", ErrRoleContract, strings.Join(bad, "; "))
	}
	return nil
}

// roleGate caches a passing check only; a failure is re-checked on the next call, so a corrected role setup needs no restart.
type roleGate struct {
	mu sync.Mutex
	ok bool
}

func (g *roleGate) admit(ctx context.Context, d db.DB, o db.TxOptions) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ok {
		return nil
	}
	o.System, o.ReadOnly = true, true
	if err := d.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error { return CheckRoleContract(ctx, tx) }); err != nil {
		return fmt.Errorf("events: refusing to start: %w", err)
	}
	g.ok = true
	return nil
}
