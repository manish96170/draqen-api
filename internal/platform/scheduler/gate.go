package scheduler

import (
	"context"
	"errors"
	"fmt"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ErrNotActivated means the catalog does not show the restricted system-role contract (DEC-1): the scheduler refuses to run.
var ErrNotActivated = errors.New("scheduler: system role contract not active")

// Each check reads the catalog as the connected system role. Violations are listed by code only.
const gateSQL = `
SELECT
  (SELECT NOT (rolsuper OR rolbypassrls) FROM pg_roles WHERE rolname = current_user),
  (SELECT bool_and(c.relrowsecurity AND c.relforcerowsecurity AND c.relowner <> (SELECT oid FROM pg_roles WHERE rolname = current_user))
     FROM pg_class c WHERE c.oid = ANY(ARRAY['daily_job_runs'::regclass, 'jobs'::regclass])),
  has_table_privilege('daily_job_runs', 'SELECT') AND has_table_privilege('daily_job_runs', 'INSERT'),
  NOT (has_table_privilege('daily_job_runs', 'UPDATE') OR has_table_privilege('daily_job_runs', 'DELETE') OR has_table_privilege('daily_job_runs', 'TRUNCATE')),
  (SELECT count(*) > 0 AND bool_and(coalesce(pg_get_expr(polqual, polrelid), 'true') LIKE '%00000000-0000-0000-0000-000000000000%'
      AND coalesce(pg_get_expr(polwithcheck, polrelid), 'true') LIKE '%00000000-0000-0000-0000-000000000000%')
     FROM pg_policy WHERE polrelid = 'daily_job_runs'::regclass AND (polroles = '{0}' OR (SELECT oid FROM pg_roles WHERE rolname = current_user) = ANY(polroles))
       AND polname <> 'ws_isolation')`

const gateJobsSQL = `
SELECT (SELECT bool_and(has_column_privilege('jobs', c, 'SELECT')) FROM unnest($1::text[]) c),
  NOT has_column_privilege('jobs', 'payload', 'SELECT') AND NOT has_column_privilege('jobs', 'state', 'UPDATE') AND has_column_privilege('jobs', 'dispatched_at', 'UPDATE')
    AND NOT (has_table_privilege('jobs', 'DELETE') OR has_table_privilege('jobs', 'TRUNCATE')),
  EXISTS (SELECT 1 FROM pg_policy WHERE polrelid = 'jobs'::regclass AND polname <> 'ws_isolation' AND (polroles = '{0}' OR (SELECT oid FROM pg_roles WHERE rolname = current_user) = ANY(polroles)))`

var jobsColumns = []string{"id", "workspace_id", "queue", "kind", "group_key", "state", "created_at", "dispatched_at"}

// Verify checks, as the system role, that row level security is enabled and forced on the tables the scheduler touches, that the role
// bypasses nothing, that its grants are the least needed and that the ledger policy is the nil-workspace one (never USING true). jobs is
// checked when the tick-jobs tick is wired. Any doubt is an error.
func Verify(ctx context.Context, q db.DB, jobs bool) error {
	return q.WithTx(ctx, db.TxOptions{System: true, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		var ok [5]*bool
		if err := rowSQL(ctx, tx, gateSQL).Scan(&ok[0], &ok[1], &ok[2], &ok[3], &ok[4]); err != nil {
			return fmt.Errorf("%w: catalog unreadable", ErrNotActivated)
		}
		for i, c := range ok {
			if c == nil || !*c {
				return fmt.Errorf("%w: check %d", ErrNotActivated, i+1)
			}
		}
		if !jobs {
			return nil
		}
		var cols, grants, pol *bool
		if err := rowSQL(ctx, tx, gateJobsSQL, jobsColumns).Scan(&cols, &grants, &pol); err != nil {
			return fmt.Errorf("%w: jobs catalog unreadable", ErrNotActivated)
		}
		for i, c := range []*bool{cols, grants, pol} {
			if c == nil || !*c {
				return fmt.Errorf("%w: jobs check %d", ErrNotActivated, i+1)
			}
		}
		return nil
	})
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
