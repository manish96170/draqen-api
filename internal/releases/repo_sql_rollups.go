package releases

// SQL of the version counters rollup (F11-12). Every statement names workspace_id; RLS isolates the workspace as well.

// sqlRollupResolve: $1 workspace, $2 version hints from an event (never trusted: only live versions of the workspace survive), $3 issues of the event,
// $4 limit. A deleted issue keeps its links, so its versions are found as well.
const sqlRollupResolve = `-- name: RollupResolve :many
-- visibility:exempt reads only version ids (the fix links of the issues of an event) for the counters rollup, returns no issue data
SELECT id FROM (
  SELECT v.id FROM versions v WHERE v.workspace_id = $1 AND v.deleted_at IS NULL AND v.id = ANY($2::uuid[])
  UNION
  SELECT v.id FROM issue_versions iv JOIN versions v ON v.workspace_id = iv.workspace_id AND v.id = iv.version_id
  WHERE iv.workspace_id = $1 AND iv.issue_id = ANY($3::uuid[]) AND iv.kind = 'fix' AND v.deleted_at IS NULL
) x ORDER BY id LIMIT $4`

// sqlRollupLock serialises the recomputes of one version: the next statement then reads a snapshot taken after every earlier recompute committed.
const sqlRollupLock = `-- name: RollupLock :one
SELECT id FROM versions WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL FOR UPDATE`

// sqlRollupSet recomputes the counters of ONE version from its live fix links in one statement (the same count columns as LiveCounts) and writes only a
// change, so a repeat is a no-op and touches nothing. $1 workspace, $2 version.
// The job runs as the app role and issues.security_level_guard hides restricted issues from it, while issue_versions (workspace isolation only) shows every
// link. restricted_count is therefore links minus the issues the role can read (soft-deleted ones are readable, so they cancel out): a LOWER BOUND of the
// hidden issues, > 0 whenever one exists, which makes withLive serve live counts (RULE-30: stored counters only when no restricted issue exists).
const sqlRollupSet = `-- name: RollupSet :execrows
-- visibility:exempt counts every readable fix link of the version: the stored counters serve internal viewers of a version without a restricted issue (RULE-30)
UPDATE versions v SET issue_count = c.n, fixed_count = c.fixed, done_count = c.done, unresolved_count = c.unresolved, restricted_count = c.restricted
FROM (SELECT ` + countCols + `, (SELECT count(*) FROM issue_versions l WHERE l.workspace_id = $1 AND l.version_id = $2 AND l.kind = 'fix')
    - (SELECT count(*) FROM issue_versions l JOIN issues x ON x.workspace_id = l.workspace_id AND x.id = l.issue_id
       WHERE l.workspace_id = $1 AND l.version_id = $2 AND l.kind = 'fix')` + countFrom +
	`iv.workspace_id = $1 AND iv.version_id = $2 AND iv.kind = 'fix' AND i.deleted_at IS NULL) AS c(n, fixed, done, unresolved, restricted)
WHERE v.workspace_id = $1 AND v.id = $2 AND v.deleted_at IS NULL
  AND (v.issue_count, v.fixed_count, v.done_count, v.unresolved_count, v.restricted_count) IS DISTINCT FROM (c.n, c.fixed, c.done, c.unresolved, c.restricted)`

// sqlRollupPage is one keyset page of live version ids for the reconcile: $1 workspace, $2 after id, $3 size.
const sqlRollupPage = `-- name: RollupPage :many
SELECT id FROM versions WHERE workspace_id = $1 AND deleted_at IS NULL AND id > $2 ORDER BY id LIMIT $3`
