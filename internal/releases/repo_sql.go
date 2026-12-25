package releases

// SQL of the versions store, sqlc-style names. Every statement names workspace_id; RLS isolates the workspace as well.

const versionCols = `v.id, v.workspace_id, v.scope_type, v.team_id, v.project_id, r.id, v.name, v.description_text, v.state,
  v.start_date, v.release_date, v.released_at, v.sort_key, v.issue_count, v.fixed_count, v.done_count, v.unresolved_count, v.restricted_count,
  v.origin, v.version, v.created_at, v.updated_at, v.archived_at, v.deleted_at`

const versionFrom = ` FROM versions v LEFT JOIN releases r ON r.workspace_id = v.workspace_id AND r.version_id = v.id`

const getWhere = ` WHERE v.workspace_id = $1 AND v.id = $2 AND v.deleted_at IS NULL`

const (
	sqlGet  = "-- name: VersionGet :one\nSELECT " + versionCols + versionFrom + getWhere
	sqlLock = "-- name: VersionLock :one\nSELECT " + versionCols + versionFrom + getWhere + " FOR UPDATE OF v"
)

// sqlList: $1 workspace, $2 team, $3 project, $4 states text[] (NULL = all), $5 include archived, $6 name query (” = none),
// $7 cursor sort_key (NULL = first page), $8 cursor id, $9 limit, $10 viewer (NULL = no team filter). The deleted_at predicate is a literal so the partial indexes apply.
const sqlList = `-- name: VersionList :many
SELECT ` + versionCols + versionFrom + `
WHERE v.workspace_id = $1 AND v.deleted_at IS NULL
  AND ($2::uuid IS NULL OR v.team_id = $2) AND ($3::uuid IS NULL OR v.project_id = $3)
  AND ($4::text[] IS NULL OR v.state = ANY($4::text[])) AND ($5::bool OR v.archived_at IS NULL)
  AND ($6::text = '' OR position(lower($6::text) in lower(v.name)) > 0)
  AND ($7::text IS NULL OR (v.sort_key, v.id) > ($7::text, $8::uuid))
  AND ($10::uuid IS NULL OR v.team_id IS NULL OR EXISTS (SELECT 1 FROM teams t WHERE t.workspace_id = v.workspace_id AND t.id = v.team_id
    AND (NOT t.is_private OR EXISTS (SELECT 1 FROM team_members tm WHERE tm.workspace_id = t.workspace_id AND tm.team_id = t.id AND tm.user_id = $10))))
ORDER BY v.sort_key, v.id LIMIT $9`

// sqlInsert: $1 id, $2 workspace, $3 scope, $4 team, $5 project, $6 name, $7 description, $8 start, $9 release date, $10 sort key, $11 creator, $12 now.
const sqlInsert = `-- name: VersionInsert :exec
INSERT INTO versions (id, workspace_id, scope_type, team_id, project_id, name, description_text, start_date, release_date, sort_key,
  created_by_id, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8::date, $9::date, $10, $11, $12, $12)`

// sqlUpdate: $1 workspace, $2 id, $3 expected version, then name, then (set flag, value) pairs for the nullable columns, then state and sort key.
const sqlUpdate = `-- name: VersionUpdate :execrows
UPDATE versions SET
  name = coalesce($4::text, name),
  description_text = CASE WHEN $5::bool THEN $6::text ELSE description_text END,
  start_date = CASE WHEN $7::bool THEN $8::date ELSE start_date END,
  release_date = CASE WHEN $9::bool THEN $10::date ELSE release_date END,
  state = coalesce($11::text, state),
  released_at = CASE WHEN $12::bool THEN $13::timestamptz ELSE released_at END,
  archived_at = CASE WHEN $14::bool THEN $15::timestamptz ELSE archived_at END,
  sort_key = coalesce($16::text, sort_key),
  version = version + 1
WHERE workspace_id = $1 AND id = $2 AND version = $3 AND deleted_at IS NULL`

const sqlPublished = `-- name: VersionHasPublished :one
SELECT EXISTS (SELECT 1 FROM releases WHERE workspace_id = $1 AND version_id = $2 AND status = 'published')`

const sqlDropLinks = `-- name: VersionDropLinks :exec
DELETE FROM issue_versions WHERE workspace_id = $1 AND version_id = $2`

const sqlSoftDelete = `-- name: VersionSoftDelete :exec
UPDATE versions SET deleted_at = $3, version = version + 1 WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL`

const sqlMaxKey = `-- name: VersionMaxKey :one
SELECT coalesce(max(sort_key), '') FROM versions WHERE workspace_id = $1 AND deleted_at IS NULL`

const sqlKeyOf = `-- name: VersionKeyOf :one
SELECT sort_key FROM versions WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL`

const sqlKeyBelow = `-- name: VersionKeyBelow :one
SELECT coalesce(max(sort_key), '') FROM versions WHERE workspace_id = $1 AND deleted_at IS NULL AND sort_key < $2`

// sqlScope counts the versions among $2 whose scope contains the issue $3 (RULE-23). It reads only the team and project of the issue and
// returns no issue data, so it needs no viewer predicate.
const sqlScope = `-- name: VersionScopeMismatches :one
-- visibility:exempt reads only team_id and project_id of the issue to compare scopes, returns counts
SELECT count(*) FILTER (WHERE NOT (v.scope_type = 'workspace' OR (v.scope_type = 'team' AND v.team_id IS NOT DISTINCT FROM i.team_id)
         OR (v.scope_type = 'project' AND v.project_id IS NOT DISTINCT FROM i.project_id))), count(*)
FROM versions v CROSS JOIN issues i
WHERE v.workspace_id = $1 AND v.id = ANY($2::uuid[]) AND v.deleted_at IS NULL AND i.workspace_id = $1 AND i.id = $3`

// issueHead opens the scope listing: the composed visibility predicate (alias i) follows, then the caller's own filters (repo_issues.go).
const issueHead = `SELECT i.id, t.key || '-' || i.number::text, i.title, i.status_id, i.status_category, i.issue_type_id, i.priority, i.sort_key,
  coalesce((SELECT array_agg(ia.user_id ORDER BY ia.is_primary DESC, ia.added_at, ia.user_id) FROM issue_assignees ia
    WHERE ia.workspace_id = i.workspace_id AND ia.issue_id = i.id), '{}')
FROM issue_versions iv
JOIN issues i ON i.workspace_id = iv.workspace_id AND i.id = iv.issue_id
JOIN teams t ON t.workspace_id = i.workspace_id AND t.id = i.team_id
WHERE `

const sqlTeamVisible = `-- name: TeamVisible :one
SELECT EXISTS (SELECT 1 FROM teams t WHERE t.workspace_id = $1 AND t.id = $3
  AND (NOT t.is_private OR EXISTS (SELECT 1 FROM team_members tm WHERE tm.workspace_id = t.workspace_id AND tm.team_id = t.id AND tm.user_id = $2)))`

// countCols are the four counters of a version over its fix links (issue alias i); LiveCounts and the stored rollup (repo_sql_rollups.go) share them, so a
// stored counter equals the live count of a viewer who sees every issue.
const countCols = `count(*), count(*) FILTER (WHERE i.status_category = 'completed'),
  count(*) FILTER (WHERE i.status_category IN ('completed', 'canceled')), count(*) FILTER (WHERE i.status_category NOT IN ('completed', 'canceled'))`

// countFrom is the row source of those counters.
const countFrom = `
FROM issue_versions iv
JOIN issues i ON i.workspace_id = iv.workspace_id AND i.id = iv.issue_id
WHERE `

// countHead opens the live counts of a version: the composed viewer predicate (alias i) follows (repo_counts.go).
const countHead = `SELECT ` + countCols + countFrom
