package cycles

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// PgCapacity implements CapacityStore over member_capacity.
type PgCapacity struct{}

var _ CapacityStore = PgCapacity{}

func scanCapacity(rows pgx.Rows) ([]CapacityRow, error) {
	defer rows.Close()
	var out []CapacityRow
	for rows.Next() {
		var r CapacityRow
		if err := rows.Scan(&r.ID, &r.UserID, &r.Capacity, &r.Availability, &r.TimeOffDays, &r.Note, &r.AutoCopied); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type loadFrag struct {
	head  string
	where sqlb.Fragment
	cycle uuid.UUID
}

func (f loadFrag) Write(b *sqlb.Builder) string {
	return f.head + f.where.Write(b) + " AND i.cycle_id = " + b.Arg(f.cycle) + loadGroup
}

func loadHeadOf(u CapacityUnit) string {
	switch u {
	case UnitHours:
		return loadHeadHours
	case UnitIssues:
		return loadHeadIssues
	}
	return loadHeadPoints
}

// Report reads the capacity rows of the cycle (at most MaxCapacityRows) and the load of its issues the viewer may see (RULE-30). The load is grouped by
// primary assignee; the group without one is the unassigned load. The totals cover every row and every visible issue.
func (PgCapacity) Report(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, c Cycle) (CapacityReport, error) {
	rs, err := q.Query(ctx, sqlCapacityRows, c.WorkspaceID, c.ID, MaxCapacityRows)
	if err != nil {
		return CapacityReport{}, err
	}
	rows, err := scanCapacity(rs)
	if err != nil {
		return CapacityReport{}, err
	}
	var rep CapacityReport
	if err := q.QueryRow(ctx, sqlCapacitySum, c.WorkspaceID, c.ID).Scan(&rep.CapacityTotal); err != nil {
		return CapacityReport{}, err
	}
	load, err := loadOf(ctx, q, vis, actor, c, &rep)
	if err != nil {
		return CapacityReport{}, err
	}
	for _, r := range rows {
		rep.Members = append(rep.Members, MemberLoad{CapacityRow: r, Planned: load[r.UserID][0], Completed: load[r.UserID][1]})
	}
	return rep, nil
}

func loadOf(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, c Cycle, rep *CapacityReport) (map[uuid.UUID][2]float64, error) {
	out := map[uuid.UUID][2]float64{}
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: "issue.read", Entity: "issue", Alias: "i", Mode: visibility.Count})
	if err != nil || comp.DenyAll() {
		return out, err
	}
	sql, args := sqlb.Bind(loadFrag{head: loadHeadOf(c.CapacityUnit), where: comp.Predicate(), cycle: c.ID}, 1)
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var user *uuid.UUID
		var open, done float64
		if err := rows.Scan(&user, &open, &done); err != nil {
			return nil, err
		}
		rep.PlannedTotal += open
		if user == nil {
			rep.UnassignedPlanned += open
			continue
		}
		out[*user] = [2]float64{open, done}
	}
	return out, rows.Err()
}

// WorkingDays is the workspace calendar (0 is Sunday); Monday to Friday when the workspace has no row.
func (PgCapacity) WorkingDays(ctx context.Context, q db.Querier, ws uuid.UUID) ([]int, error) {
	rows, err := q.Query(ctx, sqlWorkingDays, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return []int{1, 2, 3, 4, 5}, rows.Err()
	}
	var days []int16
	if err := rows.Scan(&days); err != nil {
		return nil, err
	}
	out := make([]int, len(days))
	for i, d := range days {
		out[i] = int(d)
	}
	return out, rows.Err()
}
