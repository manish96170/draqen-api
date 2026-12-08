package queue

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ErrRoleContract: the database roles do not meet the queue role contract (see RoleContract). Workers, the reaper and out-of-transaction
// publish refuse to run: the system role must never read a payload, and tenant data is read and finished as draqen_app under the
// workspace context (DEC-1, R2-O7, F00 U60).
var ErrRoleContract = errors.New("queue: database roles do not meet the queue role contract")

// The only jobs columns the system role may SELECT and UPDATE; payload, result and last_error are not readable by it. A tenant row is
// loaded and finished by draqen_app.
var (
	systemReadCols  = []string{"id", "workspace_id", "queue", "kind", "group_key", "priority", "state", "run_at", "attempts", "max_attempts", "backoff_s", "locked_by", "locked_until", "started_at", "created_at", "dispatched_at", "idempotency_key", "chain_id", "chain_depth", "request_id", "requested_by_id"}
	systemWriteCols = []string{"state", "run_at", "attempts", "locked_by", "locked_until", "heartbeat_at", "started_at", "finished_at", "last_error", "dispatched_at"}
	neverReadCols   = []string{"payload", "result"}
)

// RoleContract documents the exact grants the roles migration (F27-I02 / U58) must create for the queue. CheckRoleContract verifies them
// and the migration's own test must call it on the real roles (a skipped test is "not done"):
//
//	draqen_system  SELECT (id, workspace_id, queue, kind, group_key, priority, state, run_at, attempts, max_attempts, backoff_s, locked_by,
//	               locked_until, started_at, created_at, dispatched_at, idempotency_key, chain_id, chain_depth, request_id, requested_by_id) ON jobs;
//	               NOT payload, result. UPDATE (state, run_at, attempts, locked_by, locked_until, heartbeat_at, started_at, finished_at,
//	               last_error, dispatched_at) ON jobs
//	               INSERT ON jobs (system jobs without a workspace); SELECT ON job_kinds
//	               a policy ON jobs TO draqen_system for SELECT and UPDATE (it sees the lifecycle columns of every row)
//	               EXECUTE ON FUNCTION ops.system_job_payload(uuid, text): SECURITY DEFINER, returns the payload of a RUNNING row of that
//	               claim token whose workspace_id IS NULL, nothing otherwise
//	               not a member of draqen_app, no BYPASSRLS, not a superuser
//	draqen_app     SELECT, INSERT, UPDATE (the same write columns) ON jobs under the ws_isolation policy; SELECT ON job_kinds
//	jobs           ENABLE and FORCE ROW LEVEL SECURITY
//
// The SQS jobs pointer runner (F00-U120) adds one definer function, ops.claim_job_by_id, with its own check in RunByID; see ROLES-GRANTS.md.
const RoleContract = "see the doc comment"

const contractSQL = `SELECT
  coalesce(bool_and(has_column_privilege(current_user, 'jobs', c, 'SELECT')) FILTER (WHERE k = 'rs'), false),
  coalesce(bool_and(has_column_privilege(current_user, 'jobs', c, 'UPDATE')) FILTER (WHERE k = 'ws'), false),
  coalesce(bool_or(has_column_privilege(current_user, 'jobs', c, 'SELECT')) FILTER (WHERE k = 'no'), true),
   coalesce(bool_or(has_column_privilege(current_user, 'jobs', c, 'UPDATE')) FILTER (WHERE k = 'no'), true),
   coalesce(bool_or(has_column_privilege(current_user, 'jobs', a.attname, 'UPDATE')) FILTER (WHERE NOT a.attname = ANY($2::text[])), false),
   coalesce(bool_or(has_column_privilege(current_user, 'jobs', a.attname, 'SELECT')) FILTER (WHERE NOT a.attname = ANY($1::text[])), false),
  coalesce(bool_and(has_column_privilege('draqen_app', 'jobs', c, 'UPDATE')) FILTER (WHERE k = 'ws'), false),
  coalesce(bool_and(has_column_privilege('draqen_app', 'jobs', c, 'SELECT')) FILTER (WHERE k = 'rs' OR k = 'no'), false),
  has_table_privilege(current_user, 'jobs', 'INSERT'), has_table_privilege('draqen_app', 'jobs', 'INSERT'),
  has_table_privilege(current_user, 'job_kinds', 'SELECT'), has_table_privilege('draqen_app', 'job_kinds', 'SELECT'),
  coalesce((SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid = 'jobs'::regclass), false),
  EXISTS (SELECT 1 FROM pg_policies WHERE tablename = 'jobs' AND current_user::text = ANY (roles::text[]) AND cmd IN ('ALL', 'SELECT')),
  EXISTS (SELECT 1 FROM pg_policies WHERE tablename = 'jobs' AND current_user::text = ANY (roles::text[]) AND cmd IN ('ALL', 'UPDATE')),
  pg_has_role(current_user, 'draqen_app', 'MEMBER'),
  coalesce((SELECT has_function_privilege(current_user, p.oid, 'EXECUTE') AND p.prosecdef FROM pg_proc p
    WHERE p.oid = to_regprocedure('ops.system_job_payload(uuid, text)')), false),
  coalesce((SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user), true)
FROM (SELECT 'rs' k, unnest($1::text[]) c UNION ALL SELECT 'ws', unnest($2::text[]) c UNION ALL SELECT 'no', unnest($3::text[]) c) cols
CROSS JOIN LATERAL (SELECT attname FROM pg_attribute WHERE attrelid = 'jobs'::regclass AND attnum > 0 AND NOT attisdropped) a`

// CheckRoleContract runs on a connection of the system role and reports every violation of RoleContract, or nil. It reads the catalogue
// only and never touches job data.
func CheckRoleContract(ctx context.Context, q db.Querier) error {
	var ok [18]bool
	dest := make([]any, len(ok))
	for i := range ok {
		dest[i] = &ok[i]
	}
	if err := rowSQL(ctx, q, contractSQL, systemReadCols, systemWriteCols, neverReadCols).Scan(dest...); err != nil {
		return fmt.Errorf("%w: catalogue read failed (%T)", ErrRoleContract, err)
	}
	checks := []struct {
		pass bool
		what string
	}{
		{ok[0], "system role lacks SELECT on a lifecycle column of jobs"}, {ok[1], "system role lacks UPDATE on a lifecycle column of jobs"},
		{!ok[2], "system role can SELECT payload or result"}, {!ok[3], "system role can UPDATE payload or result"},
		{!ok[4], "system role can UPDATE a non-lifecycle column of jobs"}, {!ok[5], "system role can SELECT a column of jobs outside its read list (for example last_error)"},
		{ok[6], "draqen_app lacks UPDATE on a lifecycle column of jobs"}, {ok[7], "draqen_app lacks SELECT on a column of jobs"},
		{ok[8], "system role lacks INSERT on jobs"}, {ok[9], "draqen_app lacks INSERT on jobs"},
		{ok[10], "system role lacks SELECT on job_kinds"}, {ok[11], "draqen_app lacks SELECT on job_kinds"},
		{ok[12], "jobs does not ENABLE and FORCE row level security"},
		{ok[13], "no SELECT policy of jobs for the system role"}, {ok[14], "no UPDATE policy of jobs for the system role"},
		{!ok[15], "system role is a member of draqen_app"},
		{ok[16], "ops.system_job_payload(uuid, text) is missing, not SECURITY DEFINER or not executable by the system role"},
		{!ok[17], "system role is a superuser or has BYPASSRLS"},
	}
	var bad []string
	for _, c := range checks {
		if !c.pass {
			bad = append(bad, c.what)
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("%w: %s", ErrRoleContract, strings.Join(bad, "; "))
	}
	return nil
}

// roleGate caches a passing check; a failure is never cached, so a corrected role setup is picked up without a restart.
type roleGate struct {
	mu sync.Mutex
	ok bool
}

// admit is the activation gate: Subscribe, Reap and an out-of-transaction Publish call it first. It refuses with ErrRoleContract unless the
// connected system role meets the contract (or the dbtest-only test mode is on), and with the database's own error otherwise (for example
// db.ErrNoPlacement on a routed DB without Placement, db.ErrNoSystemPool in the api profile).
func (p *PG) admit(ctx context.Context) error {
	p.ready.mu.Lock()
	defer p.ready.mu.Unlock()
	if p.ready.ok {
		return nil
	}
	err := p.db.WithTx(ctx, db.TxOptions{System: true, ReadOnly: true, Placement: p.cfg.Placement}, func(ctx context.Context, tx db.Tx) error {
		if p.cfg.allowBroadSystemRole {
			return nil
		}
		return CheckRoleContract(ctx, tx)
	})
	if err != nil {
		return fmt.Errorf("queue: refusing to start: %w", err)
	}
	p.ready.ok = true
	return nil
}
