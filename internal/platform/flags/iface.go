package flags

import "context"

type Service interface {
	// Enabled: workspace from actor, instance default when none; stable hash(key, workspace or user) < rollout_percent.
	Enabled(ctx context.Context, key string) bool
	// Variant decodes the jsonb payload into v.
	Variant(ctx context.Context, key string, v any) (found bool, err error)
}
