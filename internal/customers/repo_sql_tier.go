package customers

import "github.com/google/uuid"

// SQL of the tier store. Every statement names workspace_id; RLS isolates the workspace as well.

const tierCols = `t.id, t.workspace_id, t.key, t.name, t.color, t.sort_key, t.sla_policy_id, t.sla_calendar_id, t.is_default, t.archived_at, t.version, t.created_at, t.updated_at`

const (
	sqlLockTiers     = `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`
	sqlTiersList     = `SELECT ` + tierCols + ` FROM customer_tiers t WHERE t.workspace_id = $1 AND ($2 OR t.archived_at IS NULL) ORDER BY t.sort_key, t.id`
	sqlTierByRef     = `SELECT ` + tierCols + ` FROM customer_tiers t WHERE t.workspace_id = $1 AND (($2::uuid IS NOT NULL AND t.id = $2) OR ($2::uuid IS NULL AND t.key = $3))`
	sqlTierByRefLock = sqlTierByRef + ` FOR UPDATE OF t`
	sqlTierDefault   = `SELECT ` + tierCols + ` FROM customer_tiers t WHERE t.workspace_id = $1 AND t.is_default AND t.archived_at IS NULL`
	sqlTierLast      = `SELECT coalesce(max(t.sort_key), '') FROM customer_tiers t WHERE t.workspace_id = $1 AND t.archived_at IS NULL`
	sqlTierGap       = `SELECT b.sort_key, coalesce((SELECT max(p.sort_key) FROM customer_tiers p WHERE p.workspace_id = b.workspace_id AND p.archived_at IS NULL
  AND p.id <> $3 AND p.sort_key < b.sort_key), '') FROM customer_tiers b WHERE b.workspace_id = $1 AND b.id = $2 AND b.archived_at IS NULL`
	sqlTierInsert = `INSERT INTO customer_tiers AS t (id, workspace_id, key, name, color, sort_key, sla_policy_id, sla_calendar_id, is_default)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT DO NOTHING RETURNING ` + tierCols
	sqlTierSave = `UPDATE customer_tiers AS t SET name = $3, color = $4, sort_key = $5, sla_policy_id = $6, sla_calendar_id = $7, is_default = $8, version = t.version + 1
WHERE t.workspace_id = $1 AND t.id = $2 AND t.archived_at IS NULL AND t.version = $9 RETURNING ` + tierCols
	sqlTierArchive = `UPDATE customer_tiers AS t SET archived_at = now(), is_default = false, version = t.version + 1
WHERE t.workspace_id = $1 AND t.id = $2 AND t.archived_at IS NULL AND t.version = $3 RETURNING ` + tierCols
	sqlTierClearDefault = `UPDATE customer_tiers AS t SET is_default = false, version = t.version + 1
WHERE t.workspace_id = $1 AND t.is_default AND t.archived_at IS NULL AND t.id <> $2 RETURNING ` + tierCols
	sqlTierCount    = `SELECT count(*) FROM customers c WHERE c.workspace_id = $1 AND c.tier_id = $2`
	sqlTierMoveLive = `UPDATE customers c SET tier_id = $3, version = c.version + 1 FROM (SELECT x.id FROM customers x WHERE x.workspace_id = $1 AND x.tier_id = $2
  AND x.deleted_at IS NULL ORDER BY x.id LIMIT $4 FOR UPDATE) b WHERE c.workspace_id = $1 AND c.id = b.id RETURNING ` + moveCols
	sqlTierMoveGone = `UPDATE customers c SET tier_id = $3, version = c.version + 1 FROM (SELECT x.id FROM customers x WHERE x.workspace_id = $1 AND x.tier_id = $2 AND x.deleted_at IS NOT NULL ORDER BY x.id FOR UPDATE) b WHERE c.workspace_id = $1 AND c.id = b.id`
	sqlPolicyOK     = `SELECT EXISTS (SELECT 1 FROM sla_policies p WHERE p.workspace_id = $1 AND p.id = $2)`
	sqlCalendarOK   = `SELECT EXISTS (SELECT 1 FROM calendars k WHERE k.workspace_id = $1 AND k.id = $2)`
)

// TierLockKey is the text of the transaction advisory lock that serializes the tier writers of one workspace (default flag, sort keys, archive).
func TierLockKey(ws uuid.UUID) string { return "customers.tiers:" + ws.String() }

// moveCols are the only columns a moved customer carries: what the CustomerSnap of its events names (never a description or a financial column).
const moveCols = `c.id, c.workspace_id, c.name, c.slug, c.status, c.tier_id, c.owner_id, c.visibility_mode, c.health_score, c.sla_policy_id, c.sla_calendar_id, c.version, c.created_at, c.updated_at`

const sqlDomainsOf = `SELECT d.customer_id, d.domain::text FROM customer_domains d WHERE d.workspace_id = $1 AND d.customer_id = ANY($2::uuid[]) ORDER BY d.customer_id, d.domain::text`
