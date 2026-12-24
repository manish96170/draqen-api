package fields

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Get is getField: reads the definition with its options, then asks field.definition.read.
func (s *Service) Get(ctx context.Context, q db.Querier, actor reqctx.Actor, id uuid.UUID) (Def, error) {
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return Def{}, err
	}
	d, err := s.d.Store.Get(ctx, q, ws, id, false)
	if err != nil {
		if e := s.d.Authz.Require(ctx, actor, AtomRead, authz.Scope{}, true); e != nil {
			return Def{}, e
		}
		return Def{}, orNotFound(err)
	}
	m, err := s.d.Store.Options(ctx, q, ws, []uuid.UUID{id})
	if err != nil {
		return Def{}, err
	}
	if err = s.d.Authz.Require(ctx, actor, AtomRead, authz.Scope{}, true); err != nil {
		return Def{}, err
	}
	d.Options = m[id]
	return s.withLock(ctx, q, ws, d)
}

func (s *Service) withLock(ctx context.Context, q db.Querier, ws uuid.UUID, d Def) (Def, error) {
	j, err := s.d.Store.LockingJob(ctx, q, ws, *d.ID)
	d.LockedByJobID = j
	return d, err
}

// Patch is updateField: name, description, type_config and the sort key; the type never changes here. The version is checked under the row
// lock (409 with the current definition) and the epoch bump shares the transaction.
func (s *Service) Patch(ctx context.Context, tx db.Tx, actor reqctx.Actor, id uuid.UUID, in PatchInput) (Def, error) {
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return Def{}, err
	}
	if err = s.checkPatch(in); err != nil {
		return Def{}, err
	}
	if err = s.d.Authz.Require(ctx, actor, AtomManage, authz.Scope{}, true); err != nil {
		return Def{}, err
	}
	if err = s.d.Bump.Bump(ctx, tx, ws); err != nil {
		return Def{}, err
	}
	d, err := s.d.Store.Get(ctx, tx, ws, id, true)
	if err != nil {
		return Def{}, orNotFound(err)
	}
	if d.Version != in.ExpectedVersion {
		return Def{}, conflictWith(d)
	}
	from, err := apply(&d, in)
	if err != nil {
		return Def{}, err
	}
	d.Version, d.UpdatedAt = d.Version+1, clock.From(ctx).Now()
	if err = s.d.Store.Update(ctx, tx, ws, d); err != nil {
		return Def{}, err
	}
	return d, s.stage(ctx, tx, "field.updated", d, from)
}

func (s *Service) checkPatch(in PatchInput) error {
	if err := checkI18n("name_i18n", in.NameI18n, false); err != nil {
		return err
	}
	if err := checkI18n("description_i18n", in.DescriptionI18n, false); err != nil {
		return err
	}
	if in.IsIndexed != nil && *in.IsIndexed {
		return invalid("is_indexed", "invalid", "Indexing is not available yet.")
	}
	if in.SortKey != nil && (*in.SortKey == "" || len(*in.SortKey) > 64 || !sortKeyRe.MatchString(*in.SortKey)) {
		return invalid("sort_key", "invalid", "Not a valid sort key.")
	}
	return nil
}

func apply(d *Def, in PatchInput) (map[string]any, error) {
	from := map[string]any{}
	if in.NameI18n != nil {
		d.NameI18n, from["name_i18n"] = in.NameI18n, true
	}
	if in.DescriptionI18n != nil || in.ClearDescription {
		d.DescriptionI18n, from["description_i18n"] = in.DescriptionI18n, true
	}
	if in.TypeConfig != nil {
		_, canon, err := ParseTypeConfig(d.Type, in.TypeConfig)
		if err != nil {
			return nil, err
		}
		d.TypeConfig, from["type_config"] = canon, true
	}
	if in.IsIndexed != nil {
		d.IsIndexed = *in.IsIndexed
	}
	if in.SortKey != nil {
		d.SortKey, from["sort_key"] = *in.SortKey, true
	}
	return from, nil
}

// Config parses the stored type_config of a definition for value checks.
func (d Def) Config() (Config, error) {
	c, _, err := ParseTypeConfig(d.Type, json.RawMessage(d.TypeConfig))
	return c, err
}
