package events

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
)

// sendResult is the outcome of the send of a claim: acked rows are the acknowledged prefix of the rows; err explains why the next row (if any) is not.
type sendResult struct {
	acked int
	err   error
	pos   []map[string]queuePos // per acknowledged row: queue -> position and event id
}

func (s sendResult) queues() map[string]queuePos {
	out := map[string]queuePos{}
	for _, m := range s.pos[:s.acked] {
		for q, p := range m {
			if old, ok := out[q]; !ok || old.Less(p.Position) {
				out[q] = p
			}
		}
	}
	return out
}

func (r *PGRelay) sendClaimed(ctx context.Context, ws uuid.UUID, c *fenceClaim) sendResult {
	chain := map[string]queuePos{}
	for q, p := range c.ref.Queues {
		chain[q] = p
	}
	var msgs []Dispatch
	var owner []int
	res := sendResult{pos: make([]map[string]queuePos, len(c.rows))}
	rows := len(c.rows)
	for i, o := range c.rows {
		ds, qp, err := r.dispatches(ws, o, chain)
		if err != nil {
			res.err, rows = err, i
			break
		}
		if o.attempt > 0 {
			r.count(ctx, "relay_resend_total", 1)
		}
		res.pos[i] = qp
		for range ds {
			owner = append(owner, i)
		}
		msgs = append(msgs, ds...)
	}
	if len(msgs) > 0 {
		ok, err := r.ack.PublishAcked(ctx, msgs...)
		if len(ok) != len(msgs) {
			ok, err = make([]bool, len(msgs)), errAckShape
		}
		rowOK := make([]bool, rows)
		for i := range rowOK {
			rowOK[i] = true
		}
		for j, a := range ok {
			rowOK[owner[j]] = rowOK[owner[j]] && a
		}
		for res.acked < rows && rowOK[res.acked] {
			res.acked++
		}
		if res.acked < rows {
			if err == nil {
				err = errAckShape
			}
			res.err = err
		}
	} else {
		res.acked = rows
	}
	return res
}

// dispatches builds the messages of a row, one per destination queue, each with the position hint and the previous event of that queue's stream.
func (r *PGRelay) dispatches(ws uuid.UUID, o outRow, chain map[string]queuePos) ([]Dispatch, map[string]queuePos, error) {
	pos := Position{SyncID: o.syncID, Seq: o.seq, Micros: o.created.UnixMicro()}
	var out []Dispatch
	qp := map[string]queuePos{}
	for _, t := range o.topics {
		rt, err := RouteOf(t)
		if err != nil {
			return nil, nil, err
		}
		if _, dup := qp[rt.Queue]; dup {
			continue
		}
		h, ck := PosHint{Position: pos}, rt.Queue
		if rt.Grouped {
			h.Group, ck = o.order, rt.Queue+"\x00"+o.order
		}
		if prev, ok := chain[ck]; ok && prev.EventID != uuid.Nil {
			h.Prev = &PrevHint{Position: prev.Position, EventID: prev.EventID}
		}
		body, err := json.Marshal(ref{V: 1, OutboxID: o.id, CreatedAt: o.created.UTC(), Type: o.typ, Pos: &h})
		if err != nil {
			return nil, nil, err
		}
		d := Dispatch{Queue: rt.Queue, Workspace: ws, Payload: body, DedupeKey: o.id.String() + ":" + rt.Queue, SyncID: o.syncID, Seq: o.seq, CreatedMicros: pos.Micros}
		if rt.Grouped {
			d.GroupKey = o.order
		}
		out = append(out, d)
		qp[rt.Queue] = queuePos{Position: pos, EventID: o.id}
		chain[ck] = qp[rt.Queue]
	}
	return out, qp, nil
}
