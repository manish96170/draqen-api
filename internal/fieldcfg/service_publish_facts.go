package fieldcfg

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Facts reads the rows validation needs for a document, all scoped to the workspace.
func (d *Domain) Facts(ctx context.Context, q db.Querier, ws uuid.UUID, doc Doc) (Facts, error) {
	defs, err := d.Store.Defs(ctx, q, ws)
	if err != nil {
		return Facts{}, err
	}
	f := Facts{Fields: map[string]FieldFact{}}
	for i := range registry {
		f.Fields[BuiltinRef(registry[i].Key)] = FieldFact{Kind: KindBuiltin, Type: registry[i].Type}
	}
	byRef := map[string]DefInfo{}
	for _, x := range defs {
		f.Fields[CustomRef(x.Key)] = FieldFact{Kind: KindCustom, Type: x.Type, ID: x.ID, Archived: x.Archived, IsRole: x.IsRole, TypeConfig: x.TypeConfig}
		byRef[CustomRef(x.Key)] = x
	}
	var teams, types, statuses, roles, groups []uuid.UUID
	for i := range doc.FieldConfigs {
		r := &doc.FieldConfigs[i]
		if r.Team != nil {
			teams = append(teams, *r.Team)
		}
		if r.IssueType != nil {
			types = append(types, *r.IssueType)
		}
		statuses = append(statuses, r.RequiredStatusIDs...)
		if r.EditableBy != nil {
			roles = append(roles, r.EditableBy.RoleIDs...)
			groups = append(groups, r.EditableBy.GroupIDs...)
		}
	}
	for _, e := range []struct {
		kind string
		in   []uuid.UUID
		out  *map[uuid.UUID]bool
	}{{ExistTeams, teams, &f.Teams}, {ExistTypes, types, &f.Types}, {ExistStatuses, statuses, &f.Statuses}, {ExistRoles, roles, &f.Roles}, {ExistGroups, groups, &f.Groups}} {
		if *e.out, err = d.Store.Exist(ctx, q, ws, e.kind, e.in); err != nil {
			return Facts{}, err
		}
	}
	f.CheckDefault = func(field string, raw json.RawMessage) (string, error) {
		return d.Defaults.Check(ctx, q, ws, f.Fields[field], raw)
	}
	f.DefaultOptionState = func(field string, opt uuid.UUID) (bool, bool, error) {
		return d.Defaults.OptionArchived(ctx, q, ws, f.Fields[field], opt)
	}
	return f, nil
}
