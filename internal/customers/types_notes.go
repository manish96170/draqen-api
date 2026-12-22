package customers

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Atoms of notes and project links (F14 6.1; project.read is the planning atom that gates which projects a link may name).
const (
	AtomNoteManage  = "customer.note.manage"
	AtomProjectRead = "project.read"
)

const (
	// MaxPinnedNotes is RULE-71: at most five pinned notes per customer.
	MaxPinnedNotes = 5
	// NoteMaxBytes bounds one note document (the contract RichText text limit).
	NoteMaxBytes = 200000
	// MaxLinkedProjects is the most live linked projects of a customer, enforced at link time; the list has no cursor and returns every live link.
	MaxLinkedProjects = 500
)

// NoteRow is the stored note. It never serializes: a response goes through Note.
type NoteRow struct {
	ID, WorkspaceID, CustomerID, AuthorID uuid.UUID
	BodyJSON                              json.RawMessage
	BodyText                              string
	IsPinned                              bool
	EditedAt, DeletedAt                   *time.Time
	CreatedAt, UpdatedAt                  time.Time
}

// NotePos is the keyset position after which a page of notes continues.
type NotePos struct {
	ID     uuid.UUID
	Pinned bool
	At     time.Time
}

// Note is the contract Note: exactly these keys, edited_at null when never edited.
type Note struct {
	ID         uuid.UUID  `json:"id"`
	CustomerID uuid.UUID  `json:"customer_id"`
	AuthorID   uuid.UUID  `json:"author_id"`
	Body       NoteBody   `json:"body"`
	IsPinned   bool       `json:"is_pinned"`
	EditedAt   *time.Time `json:"edited_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

// NoteBody is the contract NoteBody: json is the {schema:1, doc} envelope, text the plain text derived from it.
type NoteBody struct {
	JSON json.RawMessage `json:"json"`
	Text string          `json:"text"`
}

// NotePage is the contract NotePage.
type NotePage struct {
	Nodes    []Note   `json:"nodes"`
	PageInfo PageInfo `json:"page_info"`
}

// NoteListQuery is listNotes: Ref is a customer uuid or slug.
type NoteListQuery struct {
	Ref   string
	First int
	After string
}

// NoteCreate is createNote. Body is required; Body.JSON is the {schema:1, doc} envelope.
type NoteCreate struct {
	Ref    string
	Body   *RichText
	Pinned bool
}

// NoteUpdate is updateNote: a nil field is left as it is.
type NoteUpdate struct {
	Ref    string
	NoteID uuid.UUID
	Body   *RichText
	Pinned *bool
}

// NoteRef names one note of a customer.
type NoteRef struct {
	Ref    string
	NoteID uuid.UUID
}

// LinkInput is linkCustomerProject.
type LinkInput struct {
	Ref       string
	ProjectID uuid.UUID
}

// ProjectLink is one item of listCustomerProjects (key is the project slug).
type ProjectLink struct {
	ProjectID uuid.UUID `json:"project_id"`
	Name      string    `json:"name"`
	Key       string    `json:"key"`
	LinkedAt  time.Time `json:"linked_at"`
}

// ProjectList is the body of listCustomerProjects.
type ProjectList struct {
	Nodes []ProjectLink `json:"nodes"`
}

func noteView(n NoteRow) Note {
	return Note{ID: n.ID, CustomerID: n.CustomerID, AuthorID: n.AuthorID, Body: NoteBody{JSON: envelope(n.BodyJSON), Text: n.BodyText},
		IsPinned: n.IsPinned, EditedAt: n.EditedAt, CreatedAt: n.CreatedAt}
}
