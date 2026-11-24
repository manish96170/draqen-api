package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// ErrPermanent marks a failure no retry can fix (malformed or forged reference, row gone, no consumer): the adapter acks it as dead (DLQ).
var ErrPermanent = errors.New("events: permanent dispatch failure")

// regList is the copy-on-write list of registered consumers (no package-level map is ever written).
var regList atomic.Pointer[[]Consumer]

// Register adds a consumer; worker boot loads all registered consumers for the queues it serves. It panics (a boot-time programming error) for
// a nil consumer, an empty or duplicate name, or a queue that is not in the route table.
func Register(c Consumer) {
	if c == nil || c.Name() == "" || !knownQueue(c.Queue()) {
		panic("events: Register needs a consumer with a name and a routed queue")
	}
	for {
		old := regList.Load()
		var next []Consumer
		if old != nil {
			next = append(next, *old...)
		}
		for _, x := range next {
			if x.Name() == c.Name() {
				panic("events: consumer registered twice: " + c.Name())
			}
		}
		next = append(next, c)
		if regList.CompareAndSwap(old, &next) {
			return
		}
	}
}

func registered(queue string) (out []Consumer) {
	if l := regList.Load(); l != nil {
		for _, c := range *l {
			if c.Queue() == queue {
				out = append(out, c)
			}
		}
	}
	return out
}

// DispatcherConfig: DB is required. Consumers defaults to the registry of Register.
type DispatcherConfig struct {
	DB        db.DB
	Metrics   obs.Metrics
	Placement *tenancy.Placement
	Consumers func(queue string) []Consumer
}

// Dispatcher runs the consumers of a queue for one relayed event: per consumer one transaction that claims the inbox, loads the envelope as
// the tenant role and calls Handle, so a failing handler rolls the claim back and the redelivery runs it again. Handlers run inside that
// transaction (ctx carries it, db.TxInfoFrom): keep them short, and enqueue a job for slow external work.
type Dispatcher struct {
	cfg  DispatcherConfig
	gate roleGate
}

func NewDispatcher(c DispatcherConfig) (*Dispatcher, error) {
	if c.DB == nil {
		return nil, errors.New("events: dispatcher needs a DB")
	}
	if c.Consumers == nil {
		c.Consumers = registered
	}
	return &Dispatcher{cfg: c}, nil
}

func permanent(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrPermanent}, a...)...)
}

// Deliver handles one message of a queue (kind, workspace and payload as stored by the relay). Transient failures are plain errors.
func (d *Dispatcher) Deliver(ctx context.Context, queue string, ws uuid.UUID, kind string, payload []byte) error {
	var r ref
	if kind != DispatchKind || json.Unmarshal(payload, &r) != nil || r.V != 1 || r.OutboxID == uuid.Nil || r.CreatedAt.IsZero() {
		return permanent("not a dispatch message")
	}
	cs := d.cfg.Consumers(queue)
	if len(cs) == 0 {
		return permanent("no consumer registered for queue %s", queue)
	}
	if err := d.gate.admit(ctx, d.cfg.DB, db.TxOptions{Placement: d.cfg.Placement}); err != nil {
		return err
	}
	var transient, final []error
	for _, c := range cs {
		err := d.runOne(ctx, c, ws, r)
		switch {
		case err == nil:
		case errors.Is(err, ErrPermanent):
			final = append(final, err)
		default:
			transient = append(transient, err)
		}
	}
	if len(transient) > 0 {
		return errors.Join(transient...)
	}
	return errors.Join(final...)
}

func (d *Dispatcher) runOne(ctx context.Context, c Consumer, ws uuid.UUID, r ref) (err error) {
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
		env, err := loadEnvelope(ctx, tx, ws, r)
		if err != nil {
			return err
		}
		outcome = "handled"
		return c.Handle(ctx, env)
	})
	if err != nil {
		outcome = "failed"
	}
	if d.cfg.Metrics != nil {
		d.cfg.Metrics.Count(ctx, "consumer_events_total", 1, obs.Dim{Key: "consumer", Value: c.Name()}, obs.Dim{Key: "outcome", Value: outcome})
	}
	return err
}

// IsPermanent reports whether err is a failure of Deliver that no retry can fix.
func IsPermanent(err error) bool { return errors.Is(err, ErrPermanent) }
