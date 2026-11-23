package entitlements

import (
	"context"

	"github.com/google/uuid"
)

type Service interface {
	Has(ctx context.Context, ws uuid.UUID, key string) bool                                // unknown key -> false (fail closed) + metric
	Limit(ctx context.Context, ws uuid.UUID, key string) (n int64, limited bool)           // limited=false means unlimited
	Check(ctx context.Context, ws uuid.UUID, key string) error                             // nil or apperr.EntitlementRequired(feature)
	CheckLimit(ctx context.Context, ws uuid.UUID, key string, current, adding int64) error // extensions {feature,key,limit,used}
	Enum(ctx context.Context, ws uuid.UUID, key string) (string, bool)
	Invalidate(ws uuid.UUID) // on plan.changed, entitlement.changed, license.updated
}
