package customers

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

func (PgStore) LabelKeyShare(ctx context.Context, q db.Querier, ws, label uuid.UUID) (bool, error) {
	return one(ctx, q, false, sqlLabelKeyShare, ws, label)
}

func (PgStore) MemberCount(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (int, error) {
	return one(ctx, q, 0, sqlMemberCount, ws, customer)
}

func (PgStore) SaveVisibility(ctx context.Context, q db.Querier, c Customer, bump int) (Customer, error) {
	var f any
	if len(c.VisibilityFilter) > 0 {
		f = string(c.VisibilityFilter)
	}
	out, err := scanRow(q.QueryRow(ctx, sqlSaveVis, c.WorkspaceID, c.ID, c.VisibilityMode, f, c.HideLabelID, c.AssigneeDisplay, bump, c.Version))
	if errors.Is(err, pgx.ErrNoRows) {
		return out, VersionConflict(nil)
	}
	return out, err
}

// ExplainRows runs EXPLAIN (FORMAT JSON) of the filter over one customer's issues (planning only, bounded by the transaction's statement timeout) and returns "Plan Rows".
func (PgStore) ExplainRows(ctx context.Context, q db.Querier, ws, customer uuid.UUID, f sqlb.Fragment) (PlanEstimate, error) {
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		return "-- visibility:exempt planner row estimate only, no row or count of issues is returned\nEXPLAIN (FORMAT JSON) SELECT 1 FROM issues i WHERE i.workspace_id = " + b.Arg(ws) + " AND i.customer_id = " + b.Arg(customer) + " AND i.deleted_at IS NULL AND " + f.Write(b)
	}), 1)
	var raw []byte
	err := q.QueryRow(ctx, stmt, args...).Scan(&raw)
	if err != nil {
		return PlanEstimate{}, err
	}
	var plans []struct {
		Plan struct {
			Rows float64 `json:"Plan Rows"`
			Cost float64 `json:"Total Cost"`
		} `json:"Plan"`
	}
	if err = json.Unmarshal(raw, &plans); err != nil || len(plans) == 0 {
		return PlanEstimate{}, errors.New("customers: unreadable plan")
	}
	return PlanEstimate{Rows: int64(plans[0].Plan.Rows), Cost: plans[0].Plan.Cost}, nil
}

// sideSQL is "issue visible to the org viewer under this side": no hide label, and a share or (customer_shared AND filter).
func sideSQL(b *sqlb.Builder, s VisSide) string {
	out := "(" + sqlShared + " OR i.visibility = 'customer_shared'"
	if s.Filter != nil {
		out += " AND " + s.Filter.Write(b)
	}
	out += ")"
	if s.HideLabel != nil {
		h := b.Arg(*s.HideLabel)
		out = "(NOT " + strings.ReplaceAll(sqlHidden, "%s", h) + " AND " + out + ")"
	}
	return out
}

// PreviewCount counts, bounded by PreviewCap, the customer's issues the actor may read that are visible under from and not under to. A missing issue
// layer (lane A gap) gives 0, the understatement, never a disclosure.
func (PgStore) PreviewCount(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ws, customer uuid.UUID, from, to VisSide) (int, bool, error) {
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: "issue.read", Entity: "issue", Alias: "i", Mode: visibility.Count})
	switch {
	case errors.Is(err, visibility.ErrLayerMissing):
		return 0, false, nil
	case err != nil:
		return 0, false, err
	case comp.DenyAll():
		return 0, false, nil
	}
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		return "SELECT count(*) FROM (SELECT 1 FROM issues i WHERE " + comp.Predicate().Write(b) + " AND i.customer_id = " + b.Arg(customer) +
			" AND i.workspace_id = " + b.Arg(ws) + " AND i.deleted_at IS NULL AND " + sideSQL(b, from) + " AND NOT " + sideSQL(b, to) + " LIMIT " + strconv.Itoa(PreviewCap+1) + ") s"
	}), 1)
	var n int
	if err = q.QueryRow(ctx, stmt, args...).Scan(&n); err != nil {
		return 0, false, err
	}
	if n > PreviewCap {
		return PreviewCap, true, nil
	}
	return n, false, nil
}

const sqlMissingHead = "SELECT x FROM unnest($2::uuid[]) AS x WHERE NOT EXISTS (SELECT 1 FROM "

var idTables = map[string]string{"team": "teams", "type": "issue_types", "labels": "labels", "components": "components", "project": "projects"}

const (
	sqlMissingTeams      = sqlMissingHead + "teams t WHERE t.workspace_id = $1 AND t.id = x)"
	sqlMissingTypes      = sqlMissingHead + "issue_types t WHERE t.workspace_id = $1 AND t.id = x)"
	sqlMissingLabels     = sqlMissingHead + "labels t WHERE t.workspace_id = $1 AND t.id = x)"
	sqlMissingComponents = sqlMissingHead + "components t WHERE t.workspace_id = $1 AND t.id = x)"
	sqlMissingProjects   = sqlMissingHead + "projects t WHERE t.workspace_id = $1 AND t.id = x)"
)

// MissingIDs lists the ids that do not exist in the workspace (a filter holds ids without a foreign key, so a foreign id would probe other tenants by count).
func (PgStore) MissingIDs(ctx context.Context, q db.Querier, ws uuid.UUID, kind string, ids []uuid.UUID) ([]uuid.UUID, error) {
	var rows pgx.Rows
	var err error
	switch kind {
	case "team":
		rows, err = q.Query(ctx, sqlMissingTeams, ws, ids)
	case "type":
		rows, err = q.Query(ctx, sqlMissingTypes, ws, ids)
	case "labels":
		rows, err = q.Query(ctx, sqlMissingLabels, ws, ids)
	case "components":
		rows, err = q.Query(ctx, sqlMissingComponents, ws, ids)
	case "project":
		rows, err = q.Query(ctx, sqlMissingProjects, ws, ids)
	default:
		return nil, errors.New("customers: unknown filter id kind")
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
