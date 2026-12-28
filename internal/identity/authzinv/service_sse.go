package authzinv

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Consumer names. The queue is the one the catalogue routes authz.invalidated to.
const (
	ConsumerName  = "identity.authzinv"
	ConsumerQueue = "events-config"
)

// Consumer is the cache-invalidator of F02 5.1: every node delivers authz.invalidated to it and it drops the local entries (workspace and actors), then
// tells the optional Publisher. Dropping is an optimisation (caches are keyed by the epoch pair), so a Publisher error is returned for retry but a
// missing Publisher is not an error. The sys-channel change_log row of the event is what the SSE hub of the platform tails.
type Consumer struct {
	drop CacheDropper
	pub  Publisher
}

var _ events.Consumer = (*Consumer)(nil)

// NewConsumer requires a cache dropper (fail closed: a consumer that acks and drops nothing would hide stale caches); pub may be nil.
func NewConsumer(drop CacheDropper, pub Publisher) (*Consumer, error) {
	if drop == nil {
		return nil, ErrNoDropper
	}
	return &Consumer{drop: drop, pub: pub}, nil
}

func (*Consumer) Name() string  { return ConsumerName }
func (*Consumer) Queue() string { return ConsumerQueue }

func (c *Consumer) Handle(ctx context.Context, env events.Envelope) error {
	if env.Type != EventType {
		return nil
	}
	var p Payload
	if err := json.Unmarshal(env.Payload, &p); err != nil || env.WorkspaceID.String() == "00000000-0000-0000-0000-000000000000" {
		return fmt.Errorf("%w: authz.invalidated payload", events.ErrPermanent)
	}
	if len(p.UserIDs) == 0 {
		c.drop.Invalidate(env.WorkspaceID)
	} else {
		for _, u := range p.UserIDs {
			c.drop.InvalidateActor(env.WorkspaceID, u)
		}
		if hasShared(p.Scopes) {
			c.drop.Invalidate(env.WorkspaceID)
		}
	}
	if c.pub == nil {
		return nil
	}
	return c.pub.PublishSys(ctx, env.WorkspaceID, p)
}

func hasShared(s []Scope) bool {
	for _, x := range s {
		if x.shared() {
			return true
		}
	}
	return false
}
