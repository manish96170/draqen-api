package filter

import (
	"context"
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// atomFieldViewAll is `field.<key>.view` with the wildcard key (01: `*` means all fields). A key-specific atom is dynamic and the
// authz lint requires constant atoms, so only the wildcard is evaluated here.
const atomFieldViewAll = "field.*.view"

// sqlCustomDefs lists the live, filterable definitions of one entity in the tenant transaction (RLS scopes the workspace; the predicate
// is explicit as well). A definition with a live explicit deny row of its concrete atom `field.<key>.view` (any role, any scope) is left out:
// F07 4.6 and permissions 1.6 make a deny on any candidate win, and the Authorizer facade takes only constant atoms (authzlint atom-const),
// so the concrete atom cannot be asked per key. Ignoring which roles the viewer holds can only hide more, never less. A definition a workspace-level field_configs layer hides (is_visible = false) is left out. Options are the
// live option keys in sort order. Order is (sort_key, key), both unique-ish and "C" collated, so it is deterministic.
const sqlCustomDefs = `-- name: FilterCustomDefs :many
SELECT d.key, d.type, d.archived_at IS NOT NULL,
       COALESCE((SELECT array_agg(o.key ORDER BY o.sort_key, o.key) FROM custom_field_options o
                  WHERE o.workspace_id = d.workspace_id AND o.field_id = d.id AND o.archived_at IS NULL), '{}')
FROM custom_field_defs d
WHERE d.workspace_id = $1 AND d.entity_type = $2 AND d.archived_at IS NULL AND d.is_filterable
  AND d.type IN ('text', 'url', 'number', 'date', 'checkbox', 'select', 'multiselect', 'user', 'multiuser', 'issue_ref')
  AND NOT EXISTS (SELECT 1 FROM field_configs c WHERE c.workspace_id = d.workspace_id AND c.custom_field_id = d.id
                   AND c.team_id IS NULL AND c.issue_type_id IS NULL AND c.is_visible = false)
  AND NOT EXISTS (SELECT 1 FROM role_permissions p WHERE p.workspace_id = d.workspace_id AND p.effect = 'deny'
                   AND p.orphaned_at IS NULL AND p.permission = 'field.' || d.key || '.view')
ORDER BY d.sort_key, d.key`

// PgCustomFields is the production CustomFieldDefs. It evaluates the strictest subset of the F06 view rule that exists today: only
// internal members who hold field.*.view see definitions; customers and guests see none (Validate refuses custom fields for them
// anyway). A definition with an explicit concrete deny row is omitted for every viewer (see sqlCustomDefs); anything that cannot be evaluated fails
// closed to an empty list.
type PgCustomFields struct{ Gate authz.Authorizer }

// List implements CustomFieldDefs; it must run inside a tenant transaction.
func (p PgCustomFields) List(ctx context.Context, e Entity) ([]CustomFieldInfo, error) {
	if !SupportsCustom(e) || p.Gate == nil {
		return nil, nil
	}
	actor, ok := reqctx.ActorFrom(ctx)
	if !ok || actor.MemberType != "internal" {
		return nil, nil
	}
	ti, ok := db.TxInfoFrom(ctx)
	if !ok || ti.Q == nil {
		return nil, errors.New("filter: custom field definitions need a tenant transaction")
	}
	d, err := p.Gate.Can(ctx, actor, atomFieldViewAll, authz.Scope{})
	if err != nil || !d.Allow {
		return nil, err
	}
	rows, err := ti.Q.Query(ctx, sqlCustomDefs, actor.WorkspaceID, string(e))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CustomFieldInfo
	for rows.Next() {
		var c CustomFieldInfo
		if err := rows.Scan(&c.Key, &c.Type, &c.Archived, &c.Options); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
