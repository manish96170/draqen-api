package customers

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

const (
	sqlLinkIns = `INSERT INTO customer_projects (id, workspace_id, customer_id, project_id, linked_by_id) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (workspace_id, customer_id, project_id) DO NOTHING RETURNING created_at`
	sqlLinkDel = `DELETE FROM customer_projects WHERE workspace_id = $1 AND customer_id = $2 AND project_id = $3`
)

func projectVis(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, mode visibility.Mode) (visibility.Composed, error) {
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: AtomProjectRead, Entity: "project", Alias: "p", Mode: mode})
	return comp, err
}

func (PgStore) ProjectVisible(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, id uuid.UUID) (ProjectLink, error) {
	comp, err := projectVis(ctx, q, vis, actor, visibility.Get)
	if err != nil {
		return ProjectLink{}, err
	}
	if comp.DenyAll {
		return ProjectLink{}, ProjectNotFound()
	}
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		return "SELECT p.id, p.name, p.slug FROM projects p WHERE " + comp.Where.Write(b) + " AND p.workspace_id = " + b.Arg(actor.WorkspaceID) +
			" AND p.deleted_at IS NULL AND p.id = " + b.Arg(id)
	}), 1)
	var p ProjectLink
	err = q.QueryRow(ctx, stmt, args...).Scan(&p.ProjectID, &p.Name, &p.Key)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ProjectNotFound()
	}
	return p, err
}

func (PgStore) LinkInsert(ctx context.Context, q db.Querier, ws, id, customer, project, by uuid.UUID) (time.Time, bool, error) {
	var at time.Time
	err := q.QueryRow(ctx, sqlLinkIns, id, ws, customer, project, by).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return at, false, nil
	}
	return at, err == nil, err
}

func (PgStore) LinkDelete(ctx context.Context, q db.Querier, ws, customer, project uuid.UUID) (bool, error) {
	tag, err := q.Exec(ctx, sqlLinkDel, ws, customer, project)
	return err == nil && tag.RowsAffected() == 1, err
}

func (PgStore) LinkList(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ws, customer uuid.UUID) ([]ProjectLink, error) {
	comp, err := projectVis(ctx, q, vis, actor, visibility.List)
	if err != nil {
		return nil, err
	}
	if comp.DenyAll {
		return []ProjectLink{}, nil
	}
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		return "SELECT p.id, p.name, p.slug, cp.created_at FROM customer_projects cp JOIN projects p ON p.workspace_id = cp.workspace_id AND p.id = cp.project_id" +
			" WHERE cp.workspace_id = " + b.Arg(ws) + " AND cp.customer_id = " + b.Arg(customer) + " AND p.deleted_at IS NULL AND " + comp.Where.Write(b) +
			" ORDER BY cp.created_at DESC, cp.id DESC LIMIT " + b.Arg(MaxLinkedProjects)
	}), 1)
	rows, err := q.Query(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProjectLink{}
	for rows.Next() {
		var p ProjectLink
		if err = rows.Scan(&p.ProjectID, &p.Name, &p.Key, &p.LinkedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
