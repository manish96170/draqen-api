package cycles

// SQL of member_capacity. Every statement names workspace_id; RLS isolates the workspace as well.

const sqlCapacityEligible = `-- name: CapacityEligible :many
SELECT wm.user_id FROM workspace_members wm
JOIN team_members tm ON tm.workspace_id = wm.workspace_id AND tm.team_id = $2 AND tm.user_id = wm.user_id
WHERE wm.workspace_id = $1 AND wm.user_id = ANY($3::uuid[]) AND wm.status = 'active' AND wm.member_type = 'internal'
  AND (wm.expires_at IS NULL OR wm.expires_at > $4::timestamptz)`

const capacityCols = `mc.id, mc.user_id, mc.capacity::float8, mc.availability_pct, mc.time_off_days::float8, mc.note, mc.auto_copied`

const sqlCapacityCurrent = `-- name: CapacityCurrent :many
SELECT ` + capacityCols + ` FROM member_capacity mc
WHERE mc.workspace_id = $1 AND mc.cycle_id = $2 AND mc.user_id = ANY($3::uuid[])`

// sqlCapacityUpsert: $1 workspace, $2 cycle, $3 unit, $4 set_by, then parallel arrays: ids, users, capacity, availability, time off, note (” is NULL).
const sqlCapacityUpsert = `-- name: CapacityUpsert :many
INSERT INTO member_capacity (id, workspace_id, cycle_id, user_id, capacity, unit, availability_pct, time_off_days, note, set_by_id, auto_copied)
SELECT u.id, $1, $2, u.user_id, round(u.capacity::numeric, 2), $3, u.avail, round(u.off::numeric, 1), nullif(u.note, ''), $4, false
FROM unnest($5::uuid[], $6::uuid[], $7::float8[], $8::int[], $9::float8[], $10::text[]) AS u(id, user_id, capacity, avail, off, note)
ON CONFLICT (cycle_id, user_id) DO UPDATE SET capacity = EXCLUDED.capacity, unit = EXCLUDED.unit, availability_pct = EXCLUDED.availability_pct,
  time_off_days = EXCLUDED.time_off_days, note = EXCLUDED.note, set_by_id = EXCLUDED.set_by_id, auto_copied = false
RETURNING id, user_id`

// sqlCapacityTotal sets the counter of the cycle; the version is not bumped (a rollup, like the other counters of the row).
const sqlCapacityTotal = `-- name: CapacityRefreshTotal :exec
UPDATE cycles SET capacity_total = (SELECT coalesce(sum(mc.capacity), 0) FROM member_capacity mc WHERE mc.workspace_id = $1 AND mc.cycle_id = $2)
WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL`

const sqlCapacityPrevious = `-- name: CapacityPrevious :one
SELECT c.id FROM cycles c WHERE c.workspace_id = $1 AND c.team_id = $2 AND c.number < $3 AND c.deleted_at IS NULL ORDER BY c.number DESC LIMIT 1`

// sqlCapacitySource: only members that are still active members of the workspace and of the team are copied (RULE-16).
const sqlCapacitySource = `-- name: CapacitySource :many
SELECT ` + capacityCols + ` FROM member_capacity mc
JOIN workspace_members wm ON wm.workspace_id = mc.workspace_id AND wm.user_id = mc.user_id AND wm.status = 'active' AND wm.member_type = 'internal'
JOIN team_members tm ON tm.workspace_id = mc.workspace_id AND tm.team_id = $3 AND tm.user_id = mc.user_id
WHERE mc.workspace_id = $1 AND mc.cycle_id = $2 ORDER BY mc.user_id LIMIT $4`

// sqlCapacityCopy: $1 workspace, $2 cycle, $3 unit, then ids, users, capacity, availability. A member that already has a row is left alone.
const sqlCapacityCopy = `-- name: CapacityCopy :execrows
INSERT INTO member_capacity (id, workspace_id, cycle_id, user_id, capacity, unit, availability_pct, time_off_days, note, set_by_id, auto_copied)
SELECT u.id, $1, $2, u.user_id, round(u.capacity::numeric, 2), $3, u.avail, 0, NULL, NULL, true
FROM unnest($4::uuid[], $5::uuid[], $6::float8[], $7::int[]) AS u(id, user_id, capacity, avail)
ON CONFLICT (cycle_id, user_id) DO NOTHING`

const sqlWorkingDays = `-- name: CapacityWorkingDays :many
SELECT r.working_days FROM workspace_regional r WHERE r.workspace_id = $1`

const sqlCapacityRows = `-- name: CapacityRows :many
SELECT ` + capacityCols + ` FROM member_capacity mc WHERE mc.workspace_id = $1 AND mc.cycle_id = $2 ORDER BY mc.user_id LIMIT $3`

const sqlCapacityCount = `-- name: CapacityCount :one
SELECT count(*) FROM member_capacity mc WHERE mc.workspace_id = $1 AND mc.cycle_id = $2`

const sqlCapacitySum = `-- name: CapacitySum :one
SELECT coalesce(sum(mc.capacity), 0)::float8 FROM member_capacity mc WHERE mc.workspace_id = $1 AND mc.cycle_id = $2`

// The load of a cycle by primary assignee (RULE-17, D-F11-3): the estimate expression differs by unit, the viewer predicate (alias i) and the cycle follow.
const (
	loadSelect = "SELECT ia.user_id, coalesce(sum("
	loadMid    = ") FILTER (WHERE i.status_category NOT IN ('completed', 'canceled')), 0)::float8, coalesce(sum("
	loadFrom   = ") FILTER (WHERE i.status_category = 'completed'), 0)::float8 FROM issues i " +
		"LEFT JOIN issue_assignees ia ON ia.workspace_id = i.workspace_id AND ia.issue_id = i.id AND ia.is_primary WHERE "
	loadGroup = " GROUP BY ia.user_id"

	loadHeadPoints = loadSelect + estPoints + loadMid + estPoints + loadFrom
	loadHeadHours  = loadSelect + estHours + loadMid + estHours + loadFrom
	loadHeadIssues = loadSelect + estIssues + loadMid + estIssues + loadFrom
)
