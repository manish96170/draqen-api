package events

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ErrFenced: another relay took the position fence of the scope after this one claimed it, so this one may neither mark rows nor move the fence.
var ErrFenced = errors.New("events: relay fence was taken by another relay")

// The position fence of a scope (one workspace, or the instance) is one row of outbox_relay_state named fence:<workspace|instance>. leader_id is the
// holder's claim token, lease_until bounds a dead holder, and last_relayed_ref holds the epoch (raised by every claim) and, per destination queue, the
// highest position and event id the transport acknowledged. The claim and the load of the outbox rows are one system transaction; the marks and the
// new positions are one system transaction that succeeds only for the holder that still owns the token and the epoch.
const (
	fenceInitSQL = `INSERT INTO outbox_relay_state (relay_name, topics) VALUES ($1, '{}') ON CONFLICT (relay_name) DO NOTHING`
	fenceLockSQL = `SELECT coalesce(leader_id, ''), coalesce(lease_until > now(), false), coalesce(last_relayed_ref, '{}'::jsonb)
 FROM outbox_relay_state WHERE relay_name = $1 FOR UPDATE`
	fenceLiveSQL = `SELECT EXISTS (SELECT 1 FROM outbox_relay_state WHERE relay_name = $1 AND leader_id IS NOT NULL AND lease_until > now())`
	fenceTakeSQL = `UPDATE outbox_relay_state SET leader_id = $2, lease_until = now() + make_interval(secs => $3::float8), last_relayed_ref = $4::jsonb WHERE relay_name = $1`
	fenceDoneSQL = `UPDATE outbox_relay_state SET leader_id = NULL, lease_until = NULL, last_relayed_ref = $2::jsonb,
 last_relayed_at = CASE WHEN $3::int > 0 THEN now() ELSE last_relayed_at END WHERE relay_name = $1`
)

type queuePos struct {
	Position
	EventID uuid.UUID `json:"event_id"`
}

type fenceRef struct {
	V      int                 `json:"v"`
	Epoch  int64               `json:"epoch"`
	Queues map[string]queuePos `json:"queues,omitempty"`
}

func fenceName(ws uuid.UUID) string {
	if ws == uuid.Nil {
		return "fence:instance"
	}
	return "fence:" + ws.String()
}

func decodeFence(raw []byte) (fenceRef, error) {
	var f fenceRef
	if err := json.Unmarshal(raw, &f); err != nil {
		return fenceRef{}, failure("fence state", err)
	}
	f.V = 1
	return f, nil
}

// fenceClaim is what the first transaction hands to the send and the second transaction: the token and epoch the holder must still own to acknowledge.
type fenceClaim struct {
	name  string
	token string
	ref   fenceRef // as claimed: the epoch is the new one, the positions are those of the last acknowledged send
	rows  []outRow
}

// takeFence locks the scope's fence row and takes it unless another holder's lease is still live.
func (r *PGRelay) takeFence(ctx context.Context, tx db.Tx, ws uuid.UUID, token string) (c *fenceClaim, busy bool, err error) {
	name := fenceName(ws)
	var got bool // the scope's advisory lock as well: it is what a relay of any other mode holds while it sends and marks, so the modes exclude each other
	if err = sqlRow(ctx, tx, lockSQL, lockArg(ws)).Scan(&got); err != nil {
		return nil, false, failure("fence lock", err)
	}
	if !got {
		return nil, true, nil
	}
	if _, err = sqlExec(ctx, tx, fenceInitSQL, name); err != nil {
		return nil, false, failure("fence init", err)
	}
	var leader string
	var live bool
	var raw []byte
	if err = sqlRow(ctx, tx, fenceLockSQL, name).Scan(&leader, &live, &raw); err != nil {
		return nil, false, failure("fence lock", err)
	}
	if live && leader != "" {
		return nil, true, nil
	}
	ref, err := decodeFence(raw)
	if err != nil {
		return nil, false, err
	}
	ref.Epoch++
	return &fenceClaim{name: name, token: token, ref: ref}, false, nil
}

func (r *PGRelay) writeTake(ctx context.Context, tx db.Tx, c *fenceClaim) error {
	b, _ := json.Marshal(c.ref)
	if _, err := sqlExec(ctx, tx, fenceTakeSQL, c.name, c.token, r.cfg.FenceLease.Seconds(), string(b)); err != nil {
		return failure("fence take", err)
	}
	return nil
}

// settleFence runs inside the acknowledging transaction: it fails with ErrFenced unless the row still carries this claim's token and epoch, then
// stores the merged positions (never lower than the stored ones) and releases the lease.
func (r *PGRelay) settleFence(ctx context.Context, tx db.Tx, ws uuid.UUID, c *fenceClaim, acked []outRow, queues map[string]queuePos) error {
	var got bool // same order as the claim: the scope's advisory lock first. A relay of another mode that holds it is sending and marking this scope, so a stale settle fails closed
	if err := sqlRow(ctx, tx, lockSQL, lockArg(ws)).Scan(&got); err != nil {
		return failure("fence lock", err)
	}
	if !got {
		return ErrFenced
	}
	var leader string
	var live bool
	var raw []byte
	if err := sqlRow(ctx, tx, fenceLockSQL, c.name).Scan(&leader, &live, &raw); err != nil {
		return failure("fence lock", err)
	}
	cur, err := decodeFence(raw)
	if err != nil {
		return err
	}
	if leader != c.token || cur.Epoch != c.ref.Epoch {
		return ErrFenced
	}
	next := fenceRef{V: 1, Epoch: cur.Epoch, Queues: map[string]queuePos{}}
	for q, p := range cur.Queues {
		next.Queues[q] = p
	}
	for q, p := range queues {
		if old, ok := next.Queues[q]; !ok || old.Less(p.Position) {
			next.Queues[q] = p
		}
	}
	b, _ := json.Marshal(next)
	if _, err := sqlExec(ctx, tx, fenceDoneSQL, c.name, string(b), len(acked)); err != nil {
		return failure("fence settle", err)
	}
	return nil
}

// fenceLive reports whether a fenced relay holds the scope (live lease). The caller holds the scope's advisory lock, and takeFence takes it too before
// it writes the lease, so one relay of another mode that checked before the claim holds the lock and keeps the fenced relay out, and one that checks
// after the claim committed sees the lease. A lease that ran out (a crashed holder) no longer blocks; the holder, if it is still alive, is then fenced.
func fenceLive(ctx context.Context, tx db.Tx, ws uuid.UUID) (live bool, err error) {
	if err = sqlRow(ctx, tx, fenceLiveSQL, fenceName(ws)).Scan(&live); err != nil {
		return false, failure("fence check", err)
	}
	return live, nil
}
