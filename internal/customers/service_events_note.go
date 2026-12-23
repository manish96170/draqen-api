package customers

import (
	"github.com/google/uuid"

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

// EventNote builds a note event and its `log` audit row (ids only, never the body). The key is the note id and a fresh id of this write (a note has no
// version column and the row timestamp is the transaction start time, which concurrent writes can share), so two writes never share a key. The payload is the catalogue's (`note {id, customer_id, body {text}, author_id}` or `note_id`); the customer is in Scope. mentions (events.md 4.2: the `mention`
// notification reads `mention_user_ids` of customer.note_added) is used by customer.note_added only.
func EventNote(typ, action string, n NoteRow, write uuid.UUID, mentions []uuid.UUID) events.Event {
	body := map[string]any{}
	if typ == evNoteDeleted {
		body["note_id"] = n.ID
	} else {
		body["note"] = map[string]any{"id": n.ID, "customer_id": n.CustomerID, "author_id": n.AuthorID, "body": map[string]any{"text": n.BodyText}}
	}
	if typ == evNoteAdded {
		body["mention_user_ids"] = nonNil(mentions)
	}
	ent := events.EntityRef{Type: NoteEntityType, ID: n.ID}
	e := internalEvent(typ, ent, n.CustomerID, n.ID.String()+":"+write.String(), body)
	return withChange(withAudit(e, "log", catData, nil), NoteEntityType, action)
}

func nonNil(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

// EventProjectLink builds customer.project_linked or customer.project_unlinked (IK A: customer, project and the sync id) with its `log` audit row on the
// customer. EventProjectAudit is the second row, on the project, so the two rows together name the relationship (a row has one target).
func EventProjectLink(typ, action string, c Customer, project uuid.UUID) events.Event {
	ent := events.EntityRef{Type: EntityType, ID: c.ID, Key: c.Slug}
	e := internalEvent(typ, ent, c.ID, c.ID.String()+":"+project.String()+":"+events.IKSync(0, 1), map[string]any{"customer_id": c.ID, "project_id": project})
	e.Scope.ProjectID = project
	return withChange(withAudit(e, "log", catData, nil), EntityType, action)
}

func EventProjectAudit(typ string, project uuid.UUID) events.AuditRow {
	return events.AuditRow{Action: typ, Outcome: "success", Level: "log", Target: events.EntityRef{Type: "project", ID: project}, Details: map[string]any{"category": catData}}
}
