package cycles

// The unfinished-issue read of the completion is exempt from the viewer predicate (it moves every one of them); the preview page is composed.

const unfinishedSQL = ` AND i.deleted_at IS NULL AND i.status_category NOT IN ('completed', 'canceled')`

// sqlUnfinished: $1 workspace, $2 cycle, $3 limit.
const sqlUnfinished = `-- name: CycleUnfinished :many
-- visibility:exempt completion moves every unfinished issue of the cycle
SELECT i.id, i.status_id FROM issues i
WHERE i.workspace_id = $1 AND i.cycle_id = $2 AND i.deleted_at IS NULL AND i.status_category NOT IN ('completed', 'canceled')
ORDER BY i.sort_key, i.id LIMIT $3`

// sqlNextTarget: $1 workspace, $2 team, $3 cooldown end of the cycle being completed.
const sqlNextTarget = `-- name: CycleNextTarget :one
SELECT c.id, c.number, c.starts_at FROM cycles c
WHERE c.workspace_id = $1 AND c.team_id = $2 AND c.deleted_at IS NULL AND c.completed_at IS NULL AND c.starts_at >= $3
ORDER BY c.starts_at, c.id LIMIT 1`

const sqlInProgress = `-- name: CycleCompletionInProgress :one
SELECT EXISTS (SELECT 1 FROM cycle_completions k WHERE k.workspace_id = $1 AND k.cycle_id = $2 AND k.undone_at IS NULL AND NOT (k.summary ? 'v'))`

// sqlInsertCompletion: $1 id, $2 workspace, $3 cycle, $4 mode, $5 completed by, $6 summary, $7 target cycle, $8 undo until, $9 now.
const sqlInsertCompletion = `-- name: CycleCompletionInsert :exec
INSERT INTO cycle_completions (id, workspace_id, cycle_id, mode, completed_by_id, summary, target_cycle_id, undo_until, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9, $9)`

// sqlInsertItems: $1 workspace, $2 completion, $3 from cycle, $4 issue ids, $5 actions, $6 target ids (” for none), $7 previous status ids.
const sqlInsertItems = `-- name: CycleCompletionItemsInsert :exec
INSERT INTO cycle_completion_items (workspace_id, completion_id, issue_id, action, from_cycle_id, to_cycle_id, prev_status_id)
SELECT $1, $2, u.issue_id, u.action, $3, nullif(u.to_id, '')::uuid, u.prev
FROM unnest($4::uuid[], $5::text[], $6::text[], $7::uuid[]) AS u(issue_id, action, to_id, prev)`

// sqlMarkCompleted: $1 workspace, $2 id, $3 expected version, $4 now.
const sqlMarkCompleted = `-- name: CycleMarkCompleted :execrows
UPDATE cycles SET completed_at = $4::timestamptz, updated_at = $4::timestamptz, version = version + 1
WHERE workspace_id = $1 AND id = $2 AND version = $3 AND completed_at IS NULL AND deleted_at IS NULL`

const (
	previewCols = `SELECT i.id, t.key::text || '-' || i.number::text, i.title, i.status_id, i.status_category, i.sort_key, `
	previewTail = `, ARRAY(SELECT a.user_id FROM issue_assignees a WHERE a.workspace_id = i.workspace_id AND a.issue_id = i.id
    ORDER BY a.is_primary DESC, a.added_at, a.user_id LIMIT 20) FROM issues i JOIN teams t ON t.workspace_id = i.workspace_id AND t.id = i.team_id WHERE `
	previewHeadPoints = previewCols + "i.estimate_points::float8" + previewTail
	previewHeadHours  = previewCols + "(i.remaining_estimate_s / 3600.0)::float8" + previewTail
	previewHeadIssues = previewCols + "1::float8" + previewTail
	previewCountHead  = `SELECT count(*) FROM issues i WHERE `
)

// sqlUnfinishedOf: $1 workspace, $2 cycle, $3 ids.
const sqlUnfinishedOf = `-- name: CycleUnfinishedOf :many
-- visibility:exempt completion validates the overrides against every unfinished issue of the cycle
SELECT i.id, i.status_id FROM issues i
WHERE i.workspace_id = $1 AND i.cycle_id = $2 AND i.id = ANY($3::uuid[]) AND i.deleted_at IS NULL AND i.status_category NOT IN ('completed', 'canceled')`
