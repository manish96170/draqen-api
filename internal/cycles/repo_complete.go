package cycles

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// PgCompletions implements Completions over cycle_completions, cycle_completion_items and the issues of the cycle. Ring seals the preview cursors
// (the shared ring of the deployment); the preview fails closed with ErrNoCursorKey without it.
type PgCompletions struct{ Ring Sealer }

var _ Completions = PgCompletions{}

func (PgCompletions) Unfinished(ctx context.Context, q db.Querier, ws uuid.UUID, c Cycle, limit int) ([]UnfinishedIssue, error) {
	rows, err := q.Query(ctx, sqlUnfinished, ws, c.ID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UnfinishedIssue
	for rows.Next() {
		var u UnfinishedIssue
		if err := rows.Scan(&u.ID, &u.StatusID); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (PgCompletions) UnfinishedOf(ctx context.Context, q db.Querier, ws, cycle uuid.UUID, ids []uuid.UUID) ([]UnfinishedIssue, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > MaxOverrides {
		return nil, fieldErr("overrides", "too_many", "Too many overrides.")
	}
	rows, err := q.Query(ctx, sqlUnfinishedOf, ws, cycle, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UnfinishedIssue
	for rows.Next() {
		var u UnfinishedIssue
		if err := rows.Scan(&u.ID, &u.StatusID); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (PgCompletions) NextTarget(ctx context.Context, q db.Querier, ws uuid.UUID, c Cycle) (*TargetCycle, error) {
	var t TargetCycle
	err := q.QueryRow(ctx, sqlNextTarget, ws, c.TeamID, c.CooldownEndsAt).Scan(&t.ID, &t.Number, &t.StartsAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return &t, err
}

func (PgCompletions) InProgress(ctx context.Context, q db.Querier, ws, cycle uuid.UUID) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, sqlInProgress, ws, cycle).Scan(&ok)
	return ok, err
}

func (PgCompletions) Insert(ctx context.Context, q db.Querier, c NewCompletion, from uuid.UUID, items []CompletionItem) error {
	now := clock.From(ctx).Now()
	if _, err := q.Exec(ctx, sqlInsertCompletion, c.ID, c.WorkspaceID, c.CycleID, c.Mode, c.CompletedBy, c.Summary, c.Target, c.UndoUntil, now); err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	issues, acts, tos, prev := make([]uuid.UUID, len(items)), make([]string, len(items)), make([]string, len(items)), make([]uuid.UUID, len(items))
	for i, it := range items {
		issues[i], acts[i], prev[i] = it.IssueID, string(it.Action), it.PrevStatus
		if it.To != uuid.Nil {
			tos[i] = it.To.String()
		}
	}
	_, err := q.Exec(ctx, sqlInsertItems, c.WorkspaceID, c.ID, from, issues, acts, tos, prev)
	return err
}

func (PgCompletions) MarkCompleted(ctx context.Context, q db.Querier, ws, id uuid.UUID, expected int, at time.Time) error {
	tag, err := q.Exec(ctx, sqlMarkCompleted, ws, id, expected, at)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrCompleted
	}
	return nil
}

func summaryJSON(s Summary) string {
	b, _ := json.Marshal(s)
	return string(b)
}
