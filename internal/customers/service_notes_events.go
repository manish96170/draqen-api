package customers

import (
	"context"
	"strconv"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Catalogue names of notes and project links (events.md 3.13).
const (
	evNoteAdded     = "customer.note_added"
	evNoteUpdated   = "customer.note_updated"
	evNoteDeleted   = "customer.note_deleted"
	evProjectLinked = "customer.project_linked"
	evProjectUnlink = "customer.project_unlinked"
)

// NoteEntityType is the change_log and outbox entity type of a note.
const NoteEntityType = "customer_note"

// emitNote stages one note event in the transaction of the write. The key is the note id and the microsecond of its last write (a note has no version
// column), so a retried transaction cannot double-emit. The payload names the customer once and never lists customer ids.
func emitNote(ctx context.Context, tx db.Tx, typ, action string, n NoteRow, at int64, mentions []uuid.UUID) error {
	body := map[string]any{"v": 1, "customer_id": n.CustomerID}
	if typ == evNoteDeleted {
		body["note_id"] = n.ID
	} else {
		body["note"] = map[string]any{"id": n.ID, "customer_id": n.CustomerID, "author_id": n.AuthorID, "is_pinned": n.IsPinned, "body": map[string]any{"text": n.BodyText}}
	}
	if typ == evNoteAdded {
		body["mention_user_ids"] = nonNil(mentions)
	}
	return events.From(tx).Emit(ctx, events.Event{Type: typ, Entity: events.EntityRef{Type: NoteEntityType, ID: n.ID}, Payload: body, Visibility: "internal",
		Audience:       events.Audience{Internal: true},
		Scope:          events.Scope{CustomerID: n.CustomerID},
		IdempotencyKey: n.ID.String() + ":" + strconv.FormatInt(at, 10),
		Change:         &events.ChangeSpec{EntityType: NoteEntityType, Action: action, Channels: []string{"ws"}}})
}

func nonNil(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}
