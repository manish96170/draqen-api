package clock

import (
	"context"
	"time"
)

type ctxKey struct{}

type system struct{}

func (system) Now() time.Time { return time.Now().UTC() }

// System returns the wall clock, always in UTC.
func System() Clock { return system{} }

// WithContext stores c so From can return it; reqctx calls it when it installs a Meta.
func WithContext(ctx context.Context, c Clock) context.Context {
	if c == nil {
		return ctx
	}
	return context.WithValue(ctx, ctxKey{}, c)
}

// From returns the clock stored by WithContext, or System() when none is set.
func From(ctx context.Context) Clock {
	if ctx != nil {
		if c, ok := ctx.Value(ctxKey{}).(Clock); ok {
			return c
		}
	}
	return System()
}
