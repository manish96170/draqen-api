package entitlements

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// ErrUnresolved is returned by LimitChecked when the limit cannot be established (workspace unresolvable, source or epoch error, unknown
// key or a key that is not a limit): the caller must not treat it as "no limit" or as a limit of 0.
var ErrUnresolved = errors.New("entitlements: limit cannot be resolved")

// LimitChecked is Limit with an error channel: a read failure is an error, not the fail-closed (0, true) of Limit. A workspace without a
// plan has a limit of 0, as in Limit.
func (e *Engine) LimitChecked(ctx context.Context, ws uuid.UUID, key string) (int64, bool, error) {
	c := e.snapshot(ctx, ws)
	if c == nil {
		return 0, true, ErrUnresolved
	}
	f, raw, known := c.value(key, e.d.Clock.Now())
	if !known || (f.Kind != "limit" && f.Kind != "quota") {
		e.deny(ctx, "unknown_key")
		return 0, true, ErrUnresolved
	}
	if raw == nil {
		return 0, true, nil
	}
	n, limited := asLimit(raw)
	return n, limited, nil
}
