package customers

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const noteCols = `n.id, n.workspace_id, n.customer_id, n.author_id, n.body_json, n.body_text, n.is_pinned, n.edited_at, n.deleted_at, n.created_at, n.updated_at`

const (
	sqlNotesHead = `SELECT ` + noteCols + ` FROM customer_notes n WHERE n.workspace_id = $1 AND n.customer_id = $2 AND n.deleted_at IS NULL`
	sqlNotesTail = ` ORDER BY n.is_pinned DESC, n.created_at DESC, n.id DESC LIMIT `
	sqlNotesPos  = `SELECT n.is_pinned, n.created_at FROM customer_notes n WHERE n.workspace_id = $1 AND n.customer_id = $2 AND n.id = $3 AND n.deleted_at IS NULL`
	sqlNoteGet   = `SELECT ` + noteCols + ` FROM customer_notes n WHERE n.workspace_id = $1 AND n.customer_id = $2 AND n.id = $3 AND n.deleted_at IS NULL`
	sqlNoteIns   = `INSERT INTO customer_notes AS n (id, workspace_id, customer_id, author_id, body_json, body_text, is_pinned)
VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7) RETURNING ` + noteCols
	sqlNoteSave = `UPDATE customer_notes AS n SET body_json = $4::jsonb, body_text = $5, is_pinned = $6, edited_at = CASE WHEN $7 THEN now() ELSE n.edited_at END
WHERE n.workspace_id = $1 AND n.customer_id = $2 AND n.id = $3 AND n.deleted_at IS NULL RETURNING ` + noteCols
	sqlNoteDel = `UPDATE customer_notes AS n SET deleted_at = now(), is_pinned = false
WHERE n.workspace_id = $1 AND n.customer_id = $2 AND n.id = $3 AND n.deleted_at IS NULL RETURNING ` + noteCols
	sqlPinned   = `SELECT count(*) FROM customer_notes n WHERE n.workspace_id = $1 AND n.customer_id = $2 AND n.is_pinned AND n.deleted_at IS NULL`
	sqlMentions = `SELECT count(DISTINCT m.user_id) FROM workspace_members m WHERE m.workspace_id = $1 AND m.user_id = ANY($2::uuid[]) AND m.member_type = 'internal' AND m.status = 'active'`
)

func scanNote(row pgx.Row) (NoteRow, error) {
	var n NoteRow
	err := row.Scan(&n.ID, &n.WorkspaceID, &n.CustomerID, &n.AuthorID, &n.BodyJSON, &n.BodyText, &n.IsPinned, &n.EditedAt, &n.DeletedAt, &n.CreatedAt, &n.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return n, NoteNotFound()
	}
	return n, err
}

func (PgStore) NotesPage(ctx context.Context, q db.Querier, ws, customer uuid.UUID, after *uuid.UUID, limit int) ([]NoteRow, error) {
	stmt, args := sqlNotesHead+sqlNotesTail+"$3", []any{ws, customer, limit}
	if after != nil {
		var pinned bool
		var at time.Time
		err := q.QueryRow(ctx, sqlNotesPos, ws, customer, *after).Scan(&pinned, &at)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, CursorStale()
		}
		if err != nil {
			return nil, err
		}
		stmt = sqlNotesHead + ` AND (n.is_pinned, n.created_at, n.id) < ($3, $4, $5)` + sqlNotesTail + "$6"
		args = []any{ws, customer, pinned, at, *after, limit}
	}
	rows, err := q.Query(ctx, stmt, args...)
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
	stmt := sqlNoteGet
	if lock {
		stmt += " FOR UPDATE OF n"
	}
	return scanNote(q.QueryRow(ctx, stmt, ws, customer, id))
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
