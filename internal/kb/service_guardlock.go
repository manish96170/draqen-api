package kb

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const sqlGuardLock = `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`

// LockGuard takes the workspace guard lock of the RULE-4 triggers (migration published_audience_guard): one transaction advisory lock per
// workspace. Every service path that can change a guarded value (category audience, parent, delete; article category, audience, restore)
// calls it FIRST, before the language lock kbcat:<workspace>:<language> and before any row lock; the triggers then re-acquire it with
// pg_try_advisory_xact_lock, which succeeds because the transaction already holds it.
func LockGuard(ctx context.Context, q db.Querier, ws uuid.UUID) error {
	_, err := q.Exec(ctx, sqlGuardLock, "kbguard:"+ws.String())
	return err
}
