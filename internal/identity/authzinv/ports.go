package authzinv

import (
	"context"

	"github.com/google/uuid"
)

// CacheDropper is what a node's authorization cache offers; *authzcache.Loader satisfies it.
type CacheDropper interface {
	Invalidate(ws uuid.UUID)
	InvalidateActor(ws, user uuid.UUID)
}

// Publisher pushes a notice to the live connections of this node (SSE sys channel). The platform's change_log feed already carries the event to every
// node; a Publisher is the optional direct path. The default is none (a no-op): the event is never lost, clients just learn through the feed.
type Publisher interface {
	PublishSys(ctx context.Context, ws uuid.UUID, p Payload) error
}
