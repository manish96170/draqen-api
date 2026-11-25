package events

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// handlerError is what Deliver returns for a failing handler: it names the consumer only. The handler's own error can carry payload content, so
// it is neither part of Error() nor reachable by Unwrap (an error chain can be printed or inspected too); only whether it was permanent is kept.
type handlerError struct {
	consumer  string
	permanent bool
}

func (e *handlerError) Error() string   { return "events: consumer " + e.consumer + " failed" }
func (e *handlerError) Is(t error) bool { return t == ErrPermanent && e.permanent }

func handlerFailed(name string, cause error) error {
	return &handlerError{name, errors.Is(cause, ErrPermanent)}
}

func (d *Dispatcher) runOne(ctx context.Context, queue string, c Consumer, ws uuid.UUID, r ref) (err error) {
	opts := db.TxOptions{Workspace: ws, Placement: d.cfg.Placement}
	if ws == uuid.Nil {
		opts = db.TxOptions{System: true, Placement: d.cfg.Placement}
	}
	outcome := "handled"
	err = d.cfg.DB.WithTx(ctx, opts, func(ctx context.Context, tx db.Tx) error {
		outcome = "duplicate"
		first, err := Inbox(ctx, tx, c.Name(), r.OutboxID)
		if err != nil || !first {
			return err
		}
		env, err := loadEnvelope(ctx, tx, ws, queue, r)
		if err != nil {
			return err
		}
		if suppressed(env.Meta, queue) {
			outcome = "suppressed"
			return nil
		}
		if env.Meta.PayloadRef != "" {
			if env.Payload, err = d.resolve(ctx, ws, env.Meta.PayloadRef); err != nil {
				return err
			}
		}
		if ec, ok := c.(EgressConsumer); ok {
			p, err := ec.EgressPolicy(ctx, env)
			if err != nil {
				return handlerFailed(c.Name(), err)
			}
			if env.AllowEgress(p) != nil {
				outcome = "withheld"
				return nil
			}
		}
		outcome = "handled"
		if err := c.Handle(ctx, env); err != nil {
			return handlerFailed(c.Name(), err)
		}
		return nil
	})
	if err != nil {
		outcome = "failed"
	}
	if d.cfg.Metrics != nil {
		d.cfg.Metrics.Count(ctx, "consumer_events_total", 1, obs.Dim{Key: "consumer", Value: c.Name()}, obs.Dim{Key: "outcome", Value: outcome})
	}
	return err
}

func (d *Dispatcher) resolve(ctx context.Context, ws uuid.UUID, ref string) ([]byte, error) {
	if d.cfg.Resolve == nil {
		return nil, errors.New("events: spilled payload and no payload resolver configured")
	}
	p, err := d.cfg.Resolve(ctx, ws, ref)
	switch {
	case errors.Is(err, ErrPayloadGone):
		return nil, permanent("spilled payload is gone")
	case err != nil:
		return nil, errors.New("events: spilled payload could not be resolved")
	case len(p) == 0:
		return nil, errors.New("events: spilled payload resolved empty")
	}
	return p, nil
}
