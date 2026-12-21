package customers

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func scanNote(row pgx.Row) (NoteRow, error) {
	var n NoteRow
	err := row.Scan(&n.ID, &n.WorkspaceID, &n.CustomerID, &n.AuthorID, &n.BodyJSON, &n.BodyText, &n.IsPinned, &n.EditedAt, &n.DeletedAt, &n.CreatedAt, &n.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return n, NoteNotFound()
	}
	return n, err
}

func (PgStore) NotesPage(ctx context.Context, q db.Querier, ws, customer uuid.UUID, after *NotePos, limit int) ([]NoteRow, error) {
	rows, err := pgx.Rows(nil), error(nil)
	if after == nil {
		rows, err = q.Query(ctx, sqlNotesFirst, ws, customer, limit)
	} else {
		rows, err = q.Query(ctx, sqlNotesNext, ws, customer, after.Pinned, after.At, after.ID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NoteRow{}
	for rows.Next() {
		n, err := scanNote(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (PgStore) NoteGet(ctx context.Context, q db.Querier, ws, customer, id uuid.UUID, lock bool) (NoteRow, error) {
	if lock {
		return scanNote(q.QueryRow(ctx, sqlNoteGetLock, ws, customer, id))
	}
	return scanNote(q.QueryRow(ctx, sqlNoteGet, ws, customer, id))
}

func (PgStore) NoteInsert(ctx context.Context, q db.Querier, n NoteRow) (NoteRow, error) {
	return scanNote(q.QueryRow(ctx, sqlNoteIns, n.ID, n.WorkspaceID, n.CustomerID, n.AuthorID, string(n.BodyJSON), n.BodyText, n.IsPinned))
}

func (PgStore) NoteSave(ctx context.Context, q db.Querier, n NoteRow, edited bool) (NoteRow, error) {
	return scanNote(q.QueryRow(ctx, sqlNoteSave, n.WorkspaceID, n.CustomerID, n.ID, string(n.BodyJSON), n.BodyText, n.IsPinned, edited))
}

func (PgStore) NoteDelete(ctx context.Context, q db.Querier, ws, customer, id uuid.UUID) (NoteRow, error) {
	return scanNote(q.QueryRow(ctx, sqlNoteDel, ws, customer, id))
}

func (PgStore) PinnedCount(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (int, error) {
	return one(ctx, q, 0, sqlPinned, ws, customer)
}

func (PgStore) MentionsStaff(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (bool, error) {
	if len(ids) == 0 {
		return true, nil
	}
	n, err := one(ctx, q, 0, sqlMentions, ws, ids)
	return n == len(ids), err
}
