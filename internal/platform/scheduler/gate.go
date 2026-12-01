package scheduler

import (
	"context"
	"errors"
	"fmt"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// ErrNotActivated means the catalog does not show the restricted system-role contract (DEC-1): the scheduler refuses to run.
var ErrNotActivated = errors.New("scheduler: system role contract not active")

var errProbeDone = errors.New("scheduler: gate probe done")

const nilWS = `00000000-0000-0000-0000-000000000000`

// Decompiled policy text has identifier quotes removed first (quote_all_identifiers changes them), so the comparison does not depend on it.
// The reviewed policy definitions. A permissive policy that applies to the system role (directly, through PUBLIC or through any role it is a
// member of) must match one of them by expression, whatever its name; anything else is a refusal. Restrictive policies only narrow access.
//   - tenant: the app policy ws_isolation, which yields no row without a workspace setting.
//   - nil: the ledger policy of the system role, the nil workspace only.
//   - all: the system role's own policy on jobs (lifecycle columns only, by grant).
const (
	tenantRe = `^\(workspace_id = \(NULLIF\(current_setting\('app\.workspace_id'::text, true\), ''::text\)\)::uuid\)$`
	nilExpr  = `(workspace_id = '` + nilWS + `'::uuid)`

	applicable = `(polroles = '{0}' OR EXISTS (SELECT 1 FROM unnest(polroles) r WHERE r <> 0 AND pg_has_role(current_user, r, 'USAGE')))`
	gateSQL    = `
SELECT
  (SELECT NOT (rolsuper OR rolbypassrls) FROM pg_roles WHERE rolname = current_user),
  (SELECT bool_and(c.relrowsecurity AND c.relforcerowsecurity AND NOT pg_has_role(current_user, c.relowner, 'MEMBER'))
     FROM pg_class c WHERE c.oid = ANY(ARRAY['daily_job_runs'::regclass, 'jobs'::regclass])),
  has_table_privilege('daily_job_runs', 'SELECT') AND has_table_privilege('daily_job_runs', 'INSERT'),
  NOT (has_table_privilege('daily_job_runs', 'UPDATE') OR has_table_privilege('daily_job_runs', 'DELETE') OR has_table_privilege('daily_job_runs', 'TRUNCATE'))
    AND NOT EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = 'daily_job_runs'::regclass AND a.attnum > 0 AND NOT a.attisdropped
      AND a.attname <> 'ran_at' AND has_column_privilege('daily_job_runs', a.attname, 'UPDATE')),
  (SELECT bool_and(replace(pg_get_expr(polqual, polrelid), '"', '') ~ $1 OR replace(pg_get_expr(polqual, polrelid), '"', '') = $2) AND bool_or(replace(pg_get_expr(polqual, polrelid), '"', '') = $2)
     FROM pg_policy WHERE polrelid = 'daily_job_runs'::regclass AND polpermissive AND ` + applicable + `),
  (SELECT bool_and(replace(pg_get_expr(polwithcheck, polrelid), '"', '') ~ $1 OR coalesce(replace(pg_get_expr(polwithcheck, polrelid), '"', ''), $2) = $2)
     FROM pg_policy WHERE polrelid = 'daily_job_runs'::regclass AND polpermissive AND ` + applicable + `),
  -- the restrictive policy that keeps the system role on the nil workspace whatever the (forgeable) workspace setting says
  EXISTS (SELECT 1 FROM pg_policy WHERE polrelid = 'daily_job_runs'::regclass AND NOT polpermissive AND polcmd = '*' AND ` + applicable + `
     AND replace(pg_get_expr(polqual, polrelid), '"', '') = $2 AND replace(pg_get_expr(polwithcheck, polrelid), '"', '') = $2)`

	gateJobsSQL = `
SELECT (SELECT bool_and(has_column_privilege('jobs', c, 'SELECT')) FROM unnest($2::text[]) c),
  NOT has_column_privilege('jobs', 'payload', 'SELECT') AND has_column_privilege('jobs', 'dispatched_at', 'UPDATE')
    AND NOT (has_table_privilege('jobs', 'DELETE') OR has_table_privilege('jobs', 'TRUNCATE')),
  (SELECT bool_and(replace(pg_get_expr(polqual, polrelid), '"', '') ~ $1 OR replace(pg_get_expr(polqual, polrelid), '"', '') = 'true') AND bool_or(replace(pg_get_expr(polqual, polrelid), '"', '') = 'true')
     FROM pg_policy WHERE polrelid = 'jobs'::regclass AND polpermissive AND ` + applicable + `),
  EXISTS (SELECT 1 FROM pg_policy WHERE polrelid = 'jobs'::regclass AND NOT polpermissive AND polcmd = 'a' AND ` + applicable + `
     AND replace(pg_get_expr(polwithcheck, polrelid), '"', '') = '(workspace_id IS NULL)')`

	probeSQL = `INSERT INTO daily_job_runs (job, day, workspace_id) VALUES ('gate-probe', '1970-01-01', $1)`
)

var jobsColumns = []string{"id", "workspace_id", "queue", "kind", "group_key", "state", "created_at", "dispatched_at"}

// Verify checks, as the system role, that row level security is enabled and forced on the tables the scheduler touches, that the role
// bypasses nothing, that its grants are the least needed, that every policy that applies to it (inherited and PUBLIC ones included) is a
// reviewed definition, and, by trying it in a transaction that is rolled back, that the ledger accepts the nil workspace and refuses any other.
// jobs is checked when the tick-jobs tick is wired. Any doubt is an error.
func Verify(ctx context.Context, q db.DB, jobs bool) error {
	err := q.WithTx(ctx, db.TxOptions{System: true}, func(ctx context.Context, tx db.Tx) error {
		var ok [7]*bool
		if err := rowSQL(ctx, tx, gateSQL, tenantRe, nilExpr).Scan(&ok[0], &ok[1], &ok[2], &ok[3], &ok[4], &ok[5], &ok[6]); err != nil {
			return fmt.Errorf("%w: catalog unreadable", ErrNotActivated)
		}
		for i, c := range ok {
			if c == nil || !*c {
				return fmt.Errorf("%w: check %d", ErrNotActivated, i+1)
			}
		}
		if jobs {
			// The system role is shared with the queue: its jobs grants are exactly queue.RoleContract (lifecycle columns, no payload or result,
			// no other writable column). The scheduler adds only what that contract names: created_at and dispatched_at.
			if err := queue.CheckRoleContract(ctx, tx); err != nil {
				return fmt.Errorf("%w: %v", ErrNotActivated, err)
			}
			var cols, grants, pol, ins *bool
			if err := rowSQL(ctx, tx, gateJobsSQL, tenantRe, jobsColumns).Scan(&cols, &grants, &pol, &ins); err != nil {
				return fmt.Errorf("%w: jobs catalog unreadable", ErrNotActivated)
			}
			for i, c := range []*bool{cols, grants, pol, ins} {
				if c == nil || !*c {
					return fmt.Errorf("%w: jobs check %d", ErrNotActivated, i+1)
				}
			}
		}
		if err := probe(ctx, tx, nilWS, true); err != nil {
			return err
		}
		if err := probe(ctx, tx, "00000000-0000-0000-0000-00000000f00d", false); err != nil {
			return err
		}
		return errProbeDone
	})
	if errors.Is(err, errProbeDone) {
		return nil
	}
	return err
}

// probe inserts one ledger row in a savepoint and checks that row level security accepts or refuses it.
func probe(ctx context.Context, tx db.Tx, ws string, want bool) error {
	if _, err := execSQL(ctx, tx, `SAVEPOINT gate_probe`); err != nil {
		return fmt.Errorf("%w: probe unavailable", ErrNotActivated)
	}
	_, err := execSQL(ctx, tx, probeSQL, ws)
	if _, rerr := execSQL(ctx, tx, `ROLLBACK TO SAVEPOINT gate_probe`); rerr != nil {
		return fmt.Errorf("%w: probe unavailable", ErrNotActivated)
	}
	if (err == nil) != want {
		return fmt.Errorf("%w: ledger probe for %s", ErrNotActivated, map[bool]string{true: "the nil workspace", false: "another workspace"}[want])
	}
	return nil
}

// verified runs the gate once per Scheduler (a failure is not cached, so a fixed grant is picked up without a restart).
func (s *Scheduler) verified(ctx context.Context) error {
	s.gmu.Lock()
	defer s.gmu.Unlock()
	if s.readyOK {
		return nil
	}
	_, jobs := s.ticks[TickJobs]
	if err := s.gate(ctx, s.q, jobs); err != nil {
		return err
	}
	s.readyOK = true
	return nil
}
