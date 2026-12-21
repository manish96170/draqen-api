package customers

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// NotesAPI is the note part of the customer interface; handlers (F14-U-08 http, not wired) call only this.
type NotesAPI interface {
	ListNotes(ctx context.Context, actor reqctx.Actor, q NoteListQuery) (NotePage, error)
	CreateNote(ctx context.Context, actor reqctx.Actor, in NoteCreate) (Note, error)
	UpdateNote(ctx context.Context, actor reqctx.Actor, in NoteUpdate) (Note, error)
	DeleteNote(ctx context.Context, actor reqctx.Actor, in NoteRef) error
}

// ProjectsAPI is the project-link part of the customer interface.
type ProjectsAPI interface {
	ListProjects(ctx context.Context, actor reqctx.Actor, ref string) (ProjectList, error)
	LinkProject(ctx context.Context, actor reqctx.Actor, in LinkInput) (ProjectLink, error)
	UnlinkProject(ctx context.Context, actor reqctx.Actor, ref string, project uuid.UUID) error
}

var (
	_ NotesAPI    = (*Service)(nil)
	_ ProjectsAPI = (*Service)(nil)
)

// NoteStore is the customer_notes table access. Every call runs on the querier of a tenant transaction; ws is named in every statement.
type NoteStore interface {
	// NotesPage reads up to limit live notes, pinned first then newest first. after is the id of the last row of the previous page: its sort position is read
	// here, inside the transaction; a row that is gone is CursorStale.
	NotesPage(ctx context.Context, q db.Querier, ws, customer uuid.UUID, after *uuid.UUID, limit int) ([]NoteRow, error)
	// NoteGet reads a live note of the customer (NoteNotFound otherwise), locking it when lock is set.
	NoteGet(ctx context.Context, q db.Querier, ws, customer, id uuid.UUID, lock bool) (NoteRow, error)
	NoteInsert(ctx context.Context, q db.Querier, n NoteRow) (NoteRow, error)
	// NoteSave writes body and pin of a live note; edited stamps edited_at.
	NoteSave(ctx context.Context, q db.Querier, n NoteRow, edited bool) (NoteRow, error)
	// NoteDelete soft-deletes (and unpins) a live note and returns its row.
	NoteDelete(ctx context.Context, q db.Querier, ws, customer, id uuid.UUID) (NoteRow, error)
	PinnedCount(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (int, error)
	// MentionsStaff reports whether every id is an active internal member of the workspace.
	MentionsStaff(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (bool, error)
}

// ProjectStore is the customer_projects table access.
type ProjectStore interface {
	// ProjectVisible reads a live project through the project.read predicate; absent, deleted and unreadable are the same ProjectNotFound.
	ProjectVisible(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, id uuid.UUID) (ProjectLink, error)
	// LinkInsert adds the link; inserted is false (no error) when it exists.
	LinkInsert(ctx context.Context, q db.Querier, ws, id, customer, project uuid.UUID, by uuid.UUID) (at time.Time, inserted bool, err error)
	LinkCount(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (int, error)
	LinkDelete(ctx context.Context, q db.Querier, ws, customer, project uuid.UUID) (bool, error)
	// LinkList reads the links of the customer whose project the actor can read, newest link first.
	LinkList(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ws, customer uuid.UUID) ([]ProjectLink, error)
}
