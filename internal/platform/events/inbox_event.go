package events

import "github.com/google/uuid"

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

// ReasonGap is the one reason a delivery raises a catch-up: its position is above the verified tip of the stream and its predecessor is not the tip. It is a
// signal, never a reason to drop a delivery. A late arrival below the tip needs none: the catch-up that moved the tip handled it.
const ReasonGap = "gap"

// CatchUpSignal says that the stream of (Queue, Workspace) must be re-read from Postgres, starting at its durable tip. The stream is all rows that route to the
// queue, whatever their ordering key, so the tip is one position per (queue, workspace).
type CatchUpSignal struct {
	Queue     string
	Workspace uuid.UUID
	Reason    string
}
