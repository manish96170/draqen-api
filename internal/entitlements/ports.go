package entitlements

import (
	"context"

	"github.com/google/uuid"
)

// Resolver is the public interface of F25 section 2.2. Every method fails closed: an unknown key, a kind mismatch or any read error denies.
type Resolver interface {
	Has(ctx context.Context, ws uuid.UUID, key string) bool
	Limit(ctx context.Context, ws uuid.UUID, key string) (Limit, error)
	Enum(ctx context.Context, ws uuid.UUID, key string) (string, error)
	Effective(ctx context.Context, ws uuid.UUID) (map[string]EffectiveValue, error)
	// Require returns nil or *EntitlementError; a read error is returned wrapping ErrUnavailable (the caller must not proceed).
	Require(ctx context.Context, ws uuid.UUID, key string) error
	// RequireLimit denies when used+add exceeds the limit; a null limit never denies.
	RequireLimit(ctx context.Context, ws uuid.UUID, key string, used int64, add int64) error
	PlanKey(ctx context.Context, ws uuid.UUID) (string, error)
}

// MatrixSource returns the plan matrix (plans and plan_entitlements). The Postgres adapter is a follow-up; nothing here reads a table.
type MatrixSource interface {
	Matrix(ctx context.Context) (Matrix, error)
}
