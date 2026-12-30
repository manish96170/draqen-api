package groups

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// PgStore is the PostgreSQL Store.
type PgStore struct{}

var _ Store = PgStore{}

func scanGroup(r pgx.Row) (g Group, err error) {
	err = r.Scan(&g.ID, &g.WorkspaceID, &g.Name, &g.Description, &g.ExternalID, &g.MemberType, &g.Source, &g.CustomerID, &g.OrganizationID, &g.SortKey,
		&g.MemberCount, &g.ArchivedAt, &g.CreatedAt, &g.UpdatedAt, &g.Version)
	return g, err
}

func (PgStore) Get(ctx context.Context, q db.Querier, ws, id uuid.UUID, mode LockMode) (Group, error) {
	var g Group
	var err error
	switch mode {
	case LockShare:
		g, err = scanGroup(q.QueryRow(ctx, sqlLockShare, ws, id))
	case LockUpdate:
		g, err = scanGroup(q.QueryRow(ctx, sqlLockUpdate, ws, id))
	default:
		g, err = scanGroup(q.QueryRow(ctx, sqlGet, ws, id))
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Group{}, ErrNotFound
	}
	return g, err
}

func (PgStore) List(ctx context.Context, q db.Querier, ws uuid.UUID, in ListQuery, limit int) ([]Group, error) {
	var key *string
	var id uuid.UUID
	if in.After != nil {
		key, id = &in.After.SortKey, in.After.ID
	}
	rows, err := q.Query(ctx, sqlList, ws, in.MemberType, in.Q, in.IncludeArchived, key, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Group
	for rows.Next() {
		g, err := scanGroup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (PgStore) MemberStates(ctx context.Context, q db.Querier, ws uuid.UUID, users []uuid.UUID) ([]MemberState, error) {
	rows, err := q.Query(ctx, sqlStates, ws, users)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MemberState
	for rows.Next() {
		var s MemberState
		if err := rows.Scan(&s.UserID, &s.MemberType, &s.Status, &s.OrganizationID); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (PgStore) ListMembers(ctx context.Context, q db.Querier, ws, group uuid.UUID, after *uuid.UUID, limit int) ([]Member, error) {
	rows, err := q.Query(ctx, sqlListMembers, ws, group, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Member
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.UserID, &m.MemberType, &m.Source, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
