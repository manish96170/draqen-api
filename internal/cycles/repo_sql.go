package cycles

// SQL of the cycles store, sqlc-style names. Every statement names workspace_id; RLS isolates the workspace as well. The state is computed in
// SQL by stateSQL, the mirror of ComputeState (there is no cycles_v view in the migrations; the expression is the single source on the SQL side).

// stateSQL is RULE-6 over the row alias c and the parameter $3 (now), the same in every statement. It is a constant so the statements are too.
const stateSQL = `(CASE WHEN c.completed_at IS NOT NULL THEN 'completed'
  WHEN $3::timestamptz < c.starts_at THEN 'upcoming'
  WHEN $3::timestamptz < c.ends_at THEN 'current'
  WHEN $3::timestamptz < c.cooldown_ends_at THEN 'cooldown'
  ELSE 'completed' END)`

const cols = `c.id, c.workspace_id, c.team_id, c.number, c.name, c.description_text, c.starts_at, c.ends_at, c.cooldown_ends_at, c.completed_at,
  c.completion_undone_at, c.auto_created, c.review_document_id, c.capacity_unit,
  c.scope_count, c.started_count, c.completed_count, c.canceled_count, c.scope_estimate::float8, c.completed_estimate::float8,
  c.scope_added_count, c.scope_removed_count, c.capacity_total::float8, c.restricted_count,
  c.version, c.created_at, c.updated_at, c.archived_at, c.deleted_at`

const getFrom = ` FROM cycles c WHERE c.workspace_id = $1 AND c.id = $2 AND c.deleted_at IS NULL`

const (
	sqlGet  = "-- name: CycleGet :one\nSELECT " + cols + ", " + stateSQL + getFrom
	sqlLock = "-- name: CycleLock :one\nSELECT " + cols + ", " + stateSQL + getFrom + " FOR UPDATE OF c"
)

// List statements: $1 workspace, $2 team, $3 now, $4 states text[] (NULL = all), $5 cursor starts_at, $6 cursor id (NULL = first page), $7 limit.
// The partial index ix_cycles_team_list (workspace_id, team_id, starts_at DESC, id DESC) WHERE deleted_at IS NULL serves the live variants in both
// directions (a backward scan for asc); the deleted_at predicate is a literal so the planner can prove the index predicate.
const (
	listHead = "SELECT " + cols + ", " + stateSQL + `
FROM cycles c
WHERE c.workspace_id = $1 AND c.team_id = $2`
	listFilter = `
  AND ($4::text[] IS NULL OR ` + stateSQL + ` = ANY($4::text[]))`
	listDescKey = `
  AND ($5::timestamptz IS NULL OR (c.starts_at, c.id) < ($5::timestamptz, $6::uuid))
ORDER BY c.starts_at DESC, c.id DESC LIMIT $7`
	listAscKey = `
  AND ($5::timestamptz IS NULL OR (c.starts_at, c.id) > ($5::timestamptz, $6::uuid))
ORDER BY c.starts_at ASC, c.id ASC LIMIT $7`
	liveOnly = " AND c.deleted_at IS NULL"

	sqlListDesc    = "-- name: CycleListDesc :many\n" + listHead + liveOnly + listFilter + listDescKey
	sqlListAsc     = "-- name: CycleListAsc :many\n" + listHead + liveOnly + listFilter + listAscKey
	sqlListDescDel = "-- name: CycleListDescDeleted :many\n" + listHead + listFilter + listDescKey
	sqlListAscDel  = "-- name: CycleListAscDeleted :many\n" + listHead + listFilter + listAscKey
)

// sqlInsert: $1 id, $2 workspace, $3 team, $4 number, $5 name, $6 description, $7 starts, $8 ends, $9 cooldown end, $10 auto, $11 unit, $12 creator, $13 now.
const sqlInsert = `-- name: CycleInsert :exec
INSERT INTO cycles (id, workspace_id, team_id, number, name, description_text, starts_at, ends_at, cooldown_ends_at, auto_created,
  capacity_unit, created_by_id, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $13)`

// sqlUpdate: $1 workspace, $2 id, $3 expected version, $4 now, then the nullable patch fields (NULL keeps the column).
const sqlUpdate = `-- name: CycleUpdate :execrows
UPDATE cycles SET
  name = coalesce($5, name), description_text = coalesce($6, description_text),
  starts_at = coalesce($7, starts_at), ends_at = coalesce($8, ends_at), cooldown_ends_at = coalesce($9, cooldown_ends_at),
  capacity_unit = coalesce($10, capacity_unit), version = version + 1, updated_at = $4::timestamptz
WHERE workspace_id = $1 AND id = $2 AND version = $3 AND deleted_at IS NULL`

const sqlNextNumber = `-- name: CycleNextNumber :one
SELECT coalesce(max(number), 0) + 1 FROM cycles WHERE workspace_id = $1 AND team_id = $2`
