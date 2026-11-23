package reqctx

import (
	"context"
	"flag"
	"log/slog"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

type actorKey struct{}

type metaKey struct{}

func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

func ActorFrom(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(actorKey{}).(Actor)
	return a, ok
}

func MustActor(ctx context.Context) Actor {
	a, ok := ActorFrom(ctx)
	if ok {
		return a
	}
	if flag.Lookup("test.v") != nil {
		panic("reqctx: no actor in context")
	}
	slog.ErrorContext(ctx, "reqctx: no actor in context")
	return Actor{}
}

func WithMeta(ctx context.Context, m *Meta) context.Context {
	if m != nil && m.Clock != nil {
		ctx = clock.WithContext(ctx, m.Clock)
	}
	return context.WithValue(ctx, metaKey{}, m)
}
