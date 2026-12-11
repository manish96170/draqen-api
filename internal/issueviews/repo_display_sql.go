package issueviews

// SQL of the display override store, named after the sqlc convention (db/queries/issueviews). Every statement names workspace_id and,
// for saved_view_user_state, user_id: RLS isolates the workspace, the user filter makes the row own-only.

const viewVisible = `FROM saved_views v
WHERE v.workspace_id = $1 AND v.id = $2 AND v.deleted_at IS NULL
  AND (v.scope <> 'personal' OR v.owner_id = $3
       OR EXISTS (SELECT 1 FROM saved_view_shares s
                  WHERE ` + shareGrants + `))`

// shareGrants is the predicate of a share row that gives user $3 access to the view $2.
const shareGrants = `s.workspace_id = $1 AND s.saved_view_id = $2
                    AND (s.expires_at IS NULL OR s.expires_at > now())
                    AND (s.target_type = 'workspace' OR (s.target_type = 'user' AND s.target_id = $3))`

const sqlViewRef = `-- name: DisplayViewRef :one
SELECT v.team_id
` + viewVisible

// sqlViewLock is the visibility query of the write transaction with a share lock on the view row (not allowed in a read-only
// transaction). Its second column is true when the user sees the view only through a share, whose rows sqlShareLock then locks.
const sqlViewLock = `-- name: DisplayViewLock :one
SELECT v.team_id, v.scope = 'personal' AND v.owner_id <> $3
` + viewVisible + `
FOR SHARE OF v`

// sqlShareLock share-locks the rows that grant access, so a revoke (DELETE or UPDATE of such a row) waits for this transaction, and a
// revoke that committed first leaves no row to lock. Taken after the view row; a share edit that locks its view first cannot deadlock.
const sqlShareLock = `-- name: DisplayShareLock :one
SELECT s.id FROM saved_view_shares s
WHERE ` + shareGrants + `
FOR SHARE OF s
LIMIT 1`

const stateCols = `saved_view_id, display, collapsed_groups, version`

const sqlStateGet = `-- name: DisplayStateGet :one
SELECT ` + stateCols + `
FROM saved_view_user_state
WHERE workspace_id = $1 AND saved_view_id = $2 AND user_id = $3`

const sqlStateReplace = `-- name: DisplayStateReplace :one
INSERT INTO saved_view_user_state (workspace_id, saved_view_id, user_id, display, collapsed_groups)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (workspace_id, saved_view_id, user_id) DO UPDATE
  SET display = EXCLUDED.display, collapsed_groups = EXCLUDED.collapsed_groups, version = saved_view_user_state.version + 1
RETURNING ` + stateCols

const sqlStateCreate = `-- name: DisplayStateCreate :one
INSERT INTO saved_view_user_state (workspace_id, saved_view_id, user_id, display, collapsed_groups)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (workspace_id, saved_view_id, user_id) DO NOTHING
RETURNING ` + stateCols

const sqlStateUpdate = `-- name: DisplayStateUpdate :one
UPDATE saved_view_user_state
SET display = $4, collapsed_groups = $5, version = version + 1
WHERE workspace_id = $1 AND saved_view_id = $2 AND user_id = $3 AND version = $6
RETURNING ` + stateCols

const sqlStateDelete = `-- name: DisplayStateDelete :exec
DELETE FROM saved_view_user_state
WHERE workspace_id = $1 AND saved_view_id = $2 AND user_id = $3`
