package events

import (
	"sync"

	"github.com/google/uuid"
)

// Position is where an event sits in the stream of one workspace (SyncID, Seq, Micros of created_at), in lexicographic order. It is a HINT for a
// consumer: delivery never depends on it (the inbox dedupes by event id and never drops by position), it only lets a consumer notice that the
// transport delivered out of order or skipped something, and catch up from Postgres.
type Position struct {
	SyncID int64 `json:"sync_id"`
	Seq    int   `json:"seq"`
	Micros int64 `json:"micros"`
}

func (p Position) Less(o Position) bool {
	switch {
	case p.SyncID != o.SyncID:
		return p.SyncID < o.SyncID
	case p.Seq != o.Seq:
		return p.Seq < o.Seq
	}
	return p.Micros < o.Micros
}

// PosHint rides in the dispatch reference of the acked relay: the position of the event and of the event the relay sent before it to the same
// (workspace, queue, group); an ungrouped queue has no group, and a grouped one links only inside one relay batch. A consumer that has not seen Prev knows something is missing or late.
type PosHint struct {
	Position
	Group string    `json:"group,omitempty"` // ordering key of a grouped queue: order is promised, and watched, per group
	Prev  *PrevHint `json:"prev,omitempty"`
}

type PrevHint struct {
	Position
	EventID uuid.UUID `json:"event_id"`
}

// Catch-up reasons. They are signals, never a reason to drop a delivery.
const (
	ReasonGap     = "gap"     // the predecessor named by the relay has not been seen by this process
	ReasonReorder = "reorder" // the position is below the highest position this process saw for the (queue, workspace)
)

// CatchUpSignal says that the stream of (Queue, Workspace) must be re-read from Postgres between From (exclusive) and To (inclusive).
type CatchUpSignal struct {
	Queue     string
	Workspace uuid.UUID
	Group     string // ordering key of a grouped queue, "" otherwise: the re-read is limited to it
	Reason    string
	From, To  Position
}

const watchCap = 10000

// watch keeps the highest position seen per (queue, workspace, group) in this process. It is a hint store: bounded, in memory and lost on a restart (the
// first sight of a stream raises nothing), never consulted to accept or refuse a delivery.
type watch struct {
	mu sync.Mutex
	hw map[watchKey]Position
}

type watchKey struct {
	queue, group string
	ws           uuid.UUID
}

func (w *watch) observe(queue string, ws uuid.UUID, h PosHint) (CatchUpSignal, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.hw == nil {
		w.hw = map[watchKey]Position{}
	}
	k := watchKey{queue, h.Group, ws}
	have, seen := w.hw[k]
	if !seen && len(w.hw) >= watchCap {
		for old := range w.hw { // bounded: forget an arbitrary stream, it only costs one missed hint
			delete(w.hw, old)
			break
		}
	}
	if !seen || have.Less(h.Position) {
		w.hw[k] = h.Position
	}
	sig := CatchUpSignal{Queue: queue, Workspace: ws, Group: h.Group}
	switch {
	case seen && h.Less(have):
		sig.Reason, sig.From, sig.To = ReasonReorder, h.Position, have
	case seen && h.Prev != nil && have.Less(h.Prev.Position):
		sig.Reason, sig.From, sig.To = ReasonGap, have, h.Position
	default:
		return CatchUpSignal{}, false
	}
	return sig, true
}
