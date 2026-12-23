package fieldshttp

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// maxItems bounds a response: 200 custom fields plus the registry (RULE-39).
const maxItems = 400

// caller is what the first transaction proves about the caller: the facts and the field matrix of the team.
type caller struct {
	facts      Facts
	view, edit func(key string) bool
}

// Prepare loads the caller facts and the field matrix. A failed fact or matrix read is an error, never a widened view.
func (d Deps) Prepare(ctx context.Context, q db.Querier, actor reqctx.Actor, team uuid.UUID) (caller, error) {
	facts, err := d.Actors.Facts(ctx, q, actor)
	if err != nil {
		return caller{}, err
	}
	view, edit, err := d.Matrix.For(ctx, q, actor, team)
	return caller{facts: facts, view: view, edit: edit}, err
}

// Build folds the view of one caller on one (team, type); issue is nil on create. It runs after the cache read, in its own transaction.
func (d Deps) Build(ctx context.Context, q db.Querier, actor reqctx.Actor, c caller, e *fieldcfg.Effective, issue *fieldcfg.IssueView) (*Config, error) {
	team, typ := e.TeamID, e.IssueTypeID
	f := c.facts
	av := fieldcfg.ActorView{UserID: actor.UserID, Customer: f.Customer, Langs: f.Langs, RoleIDs: f.RoleIDs, GroupIDs: f.Groups, CanView: c.view, CanEdit: c.edit}
	items, err := d.Resolver.ForActor(ctx, e, av, issue)
	if err != nil {
		return nil, err
	}
	if len(items) > maxItems {
		items = items[:maxItems]
	}
	opts, err := d.options(ctx, q, actor.WorkspaceID, e, items)
	if err != nil {
		return nil, err
	}
	cfg := &Config{TeamID: team, IssueTypeID: typ, FieldsEpoch: e.Epoch, Groups: groups, Items: make([]Field, 0, len(items))}
	for i := range items {
		cfg.Items = append(cfg.Items, fieldOf(&items[i], opts))
	}
	if issue == nil {
		in := fieldcfg.DefaultsInput{Workspace: actor.WorkspaceID, TeamID: team, IssueTypeID: typ, UserID: actor.UserID}
		all, err := d.Resolver.DefaultsFor(ctx, q, in, e)
		if err != nil {
			return nil, err
		}
		for k := range all {
			if !seen(cfg.Items, k) {
				delete(all, k)
			}
		}
		cfg.Defaults = all
	}
	return cfg, cfg.seal(e.ETag)
}

func seen(items []Field, field string) bool {
	for i := range items {
		if items[i].Field == field {
			return true
		}
	}
	return false
}

func (d Deps) options(ctx context.Context, q db.Querier, ws uuid.UUID, e *fieldcfg.Effective, items []fieldcfg.ResolvedField) (map[string][]Option, error) {
	byKey := map[string]uuid.UUID{}
	for _, def := range e.Defs {
		byKey[def.Key] = def.ID
	}
	var ids []uuid.UUID
	for i := range items {
		if id, ok := byKey[items[i].Key]; ok && items[i].Kind == fieldcfg.KindCustom && (items[i].Type == "select" || items[i].Type == "multiselect") {
			ids = append(ids, id)
		}
	}
	out := map[string][]Option{}
	if len(ids) == 0 {
		return out, nil
	}
	got, err := d.Opts.Options(ctx, q, ws, ids)
	if err != nil {
		return nil, err
	}
	for k, id := range byKey {
		if o, ok := got[id]; ok {
			out[k] = o
		}
	}
	return out, nil
}

func fieldOf(f *fieldcfg.ResolvedField, opts map[string][]Option) Field {
	return Field{Field: f.Field, Kind: f.Kind, Key: f.Key, Type: f.Type, Label: f.Label, Help: f.Help, Visible: f.Visible, Editable: f.Editable,
		RequiredAlways: f.RequiredAlways, RequiredOnCreate: f.RequiredOnCreate, RequiredOnTransition: f.RequiredOnTransition, GroupKey: f.GroupKey,
		SortKey: f.SortKey, Placement: f.Placement, DefaultKind: f.DefaultKind, Options: opts[f.Key], Archived: f.Archived}
}

// finish reads the cache outside any transaction, then builds the view in a read transaction.
func (d Deps) finish(ctx context.Context, actor reqctx.Actor, c caller, team uuid.UUID, typ *uuid.UUID, issue *fieldcfg.IssueView) (*Config, error) {
	e, err := d.Cache.Effective(ctx, actor.WorkspaceID, team, typ)
	if err != nil {
		return nil, err
	}
	var cfg *Config
	err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		var err error
		cfg, err = d.Build(ctx, tx, actor, c, e, issue)
		return err
	})
	return cfg, err
}
