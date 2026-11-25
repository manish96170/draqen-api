package events

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Emit stages ev: when ev.Audit is set audit.write runs now (before any allocation); the other rows are written by Seal.
func (u *Unit) Emit(ctx context.Context, ev Event) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.sealed {
		return ErrSealed
	}
	if u.bindLocked(ctx); u.err != nil {
		return u.err
	}
	cat, vis, err := u.check(&ev)
	if err != nil {
		return err
	}
	e, err := u.build(ctx, ev, cat, vis)
	if err != nil {
		return err
	}
	if ev.Audit != nil {
		a := *ev.Audit
		if a.Action != "" && a.Action != ev.Type {
			return bad("audit action must equal the event type")
		}
		a.Action = ev.Type
		if err := u.writeAudit(ctx, a); err != nil {
			return err
		}
	}
	u.events = append(u.events, e)
	if ev.Change != nil {
		u.stageChange(ev)
	}
	return nil
}

func (u *Unit) build(ctx context.Context, ev Event, cat CatEvent, vis string) (*entry, error) {
	e, err := u.stamp(ctx, ev, cat, vis)
	if err != nil {
		return nil, err
	}
	if e.order, err = orderingKey(cat.Ordering, ev, e.id, u.ws); err != nil {
		return nil, err
	}
	raw, err := preparePayload(ev.Payload)
	if err != nil {
		return nil, err
	}
	if len(ev.UpdatedFrom) > 0 {
		if e.updated, err = encode(ev.UpdatedFrom); err != nil {
			return nil, bad("updated_from cannot be marshalled")
		}
	}
	e.suppress = union(append([]string(nil), ev.Suppress...), e.meta.Suppress)
	sort.Strings(e.suppress)
	e.ev = detach(ev)
	e.payload = raw
	if size, err := u.envelopeSize(e); err != nil {
		return nil, err
	} else if size > MaxPayloadBytes {
		if e.payload, e.ref, err = u.spill(ctx, e.id, raw, e.at); err != nil {
			return nil, err
		}
		if size, err = u.envelopeSize(e); err != nil {
			return nil, err
		} else if size > MaxPayloadBytes {
			return nil, bad("envelope metadata alone exceeds %d bytes", MaxPayloadBytes)
		}
	}
	return e, nil
}

// stamp takes id, times, chain, actor and idempotency key; the chain limits of the envelope schema are enforced here.
func (u *Unit) stamp(ctx context.Context, ev Event, cat CatEvent, vis string) (*entry, error) {
	meta := reqctx.MetaFrom(ctx)
	max := u.deps.MaxChainDepth
	if max <= 0 {
		max = 10
	}
	if meta.ChainDepth < 0 || meta.ChainDepth > max || len(meta.ChainRules) > 10 || !originSet[meta.Origin.Type] {
		return nil, bad("chain depth, chain rules or origin outside the envelope limits")
	}
	now := clock.From(ctx).Now().UTC()
	e := &entry{id: ids.New(), typ: ev.Type, vis: vis, at: ev.OccurredAt.UTC(), created: now, cat: cat, meta: *meta}
	if ev.OccurredAt.IsZero() {
		e.at = now
	}
	if cat.Idempotency == "T" {
		e.created = e.at
	}
	e.meta.ChainRules = append([]uuid.UUID(nil), meta.ChainRules...)
	if e.chain = meta.ChainID; e.chain == uuid.Nil {
		if u.chain == uuid.Nil {
			u.chain = ids.New()
		}
		e.chain = u.chain
	}
	e.actor, _ = reqctx.ActorFrom(ctx)
	e.ik = fullIK(ev.Type, ev.IdempotencyKey)
	if cat.Idempotency == "n/a" && ev.IdempotencyKey == "" {
		e.ik = ev.Type + ":" + e.id.String()
	}
	return e, nil
}

// detach copies what the caller may still mutate (slices, the version pointer, the issue row data).
func detach(ev Event) Event {
	ev.Audience = cloneAudience(ev.Audience)
	ev.InternalFields = append([]string(nil), ev.InternalFields...)
	ev.Ctx = cloneCtx(ev.Ctx)
	ev.Suppress, ev.UpdatedFrom, ev.Payload, ev.Audit, ev.Change = nil, nil, nil, nil, nil
	if ev.Entity.Version != nil {
		v := *ev.Entity.Version
		ev.Entity.Version = &v
	}
	if ev.Issue != nil {
		row := *ev.Issue
		row.Data = append(json.RawMessage(nil), row.Data...)
		ev.Issue = &row
	}
	return ev
}
