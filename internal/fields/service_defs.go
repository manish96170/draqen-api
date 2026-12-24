package fields

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/fracindex"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const maxI18nValue, maxI18nKeys, maxKeyLen = 2000, 50, 40

// builtinKeys are the keys a custom field never takes (RULE-39): the built-in registry.
func builtinKey(k string) bool {
	for _, b := range fieldcfg.Registry() {
		if b.Key == k {
			return true
		}
	}
	return false
}

func checkI18n(path string, m map[string]string, required bool) error {
	if len(m) == 0 {
		if required {
			return invalid(path, "required", "Required.")
		}
		return nil
	}
	if len(m) > maxI18nKeys {
		return invalid(path, "too_many_items", "Too many languages.")
	}
	for k, v := range m {
		if k == "" || len(k) > 35 || strings.TrimSpace(v) == "" {
			return invalid(path, "invalid", "A language tag and a non-empty text are required.")
		}
		if len([]rune(v)) > maxI18nValue {
			return invalid(path, "too_long", "Too long.")
		}
	}
	return nil
}

func kindOf(d Def) string {
	if d.IsRoleField {
		return KindRole
	}
	return KindCustom
}

func (s *Service) prepare(in CreateInput) (Def, error) {
	if len(in.Key) < 2 || len(in.Key) > maxKeyLen || !fieldKey.MatchString(in.Key) {
		return Def{}, invalid("key", "invalid", "The key is a slug: a letter, then letters, digits and underscores.")
	}
	if builtinKey(in.Key) {
		return Def{}, invalid("key", "duplicate", "The key is a built-in field.")
	}
	if in.EntityType == "" {
		in.EntityType = "issue"
	}
	if in.EntityType != "issue" && in.EntityType != "project" {
		return Def{}, invalid("entity_type", "invalid_enum", "Use issue or project.")
	}
	if in.IsRoleField && (in.Type != "user" || in.EntityType != "issue") {
		return Def{}, invalid("is_role_field", "invalid", "A role field is a user field of issues.")
	}
	if err := checkI18n("name_i18n", in.NameI18n, true); err != nil {
		return Def{}, err
	}
	if err := checkI18n("description_i18n", in.DescriptionI18n, false); err != nil {
		return Def{}, err
	}
	_, canon, err := ParseTypeConfig(in.Type, in.TypeConfig)
	if err != nil {
		return Def{}, err
	}
	if in.Type != "select" && len(in.Options) > 0 {
		return Def{}, invalid("options", "invalid", "Only a select field has options.")
	}
	return Def{Key: in.Key, Field: fieldcfg.CustomRef(in.Key), Kind: kindOf(Def{IsRoleField: in.IsRoleField}), Type: in.Type, EntityType: in.EntityType,
		NameI18n: in.NameI18n, DescriptionI18n: in.DescriptionI18n, IsRoleField: in.IsRoleField, TypeConfig: canon, SchemaVersion: 1, Version: 1}, nil
}

// Create is createField: one transaction with the fields_epoch bump, the row, its options, the audit row and the event. The 200-field limit is
// counted under the per-workspace advisory lock of the trigger, so two creates cannot both pass; the plan limit is checked from the same count.
func (s *Service) Create(ctx context.Context, tx db.Tx, actor reqctx.Actor, in CreateInput) (Def, error) {
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return Def{}, err
	}
	d, err := s.prepare(in)
	if err != nil {
		return Def{}, err
	}
	opts, err := s.options(d, nil, in.Options)
	if err != nil {
		return Def{}, err
	}
	if err = s.d.Authz.Require(ctx, actor, AtomManage, authz.Scope{}, true); err != nil {
		return Def{}, err
	}
	if d.IsRoleField {
		if err = s.d.Authz.Require(ctx, actor, AtomRole, authz.Scope{}, true); err != nil {
			return Def{}, err
		}
	}
	if err = s.d.Bump.Bump(ctx, tx, ws); err != nil {
		return Def{}, err
	}
	return s.insert(ctx, tx, actor, ws, d, opts)
}

func (s *Service) insert(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, d Def, opts []Option) (Def, error) {
	n, err := s.d.Store.CountLive(ctx, tx, ws)
	if err != nil {
		return Def{}, err
	}
	if n >= MaxPerWS {
		return Def{}, invalid("key", "too_many_items", "A workspace has at most 200 active custom fields.")
	}
	if err = s.d.Limits.CheckLimit(ctx, ws, LimitKey, int64(n), 1); err != nil {
		return Def{}, err
	}
	last, err := s.d.Store.LastSortKey(ctx, tx, ws)
	if err != nil {
		return Def{}, err
	}
	if d.SortKey, err = fracindex.TryBetween(last, ""); err != nil {
		return Def{}, err
	}
	now := clock.From(ctx).Now()
	d.ID, d.CreatedAt, d.UpdatedAt = ptr(newID()), now, now
	if ok, err := s.d.Store.Insert(ctx, tx, ws, actor.UserID, d); err != nil || !ok {
		if err == nil {
			err = invalid("key", "duplicate", "The key is taken (keys are never reused, archived fields included).")
		}
		return Def{}, err
	}
	for _, o := range opts {
		if err = s.d.Store.InsertOption(ctx, tx, ws, *d.ID, o); err != nil {
			return Def{}, err
		}
	}
	d.Options = opts
	return d, s.stage(ctx, tx, "field.created", d, nil)
}

func ptr[T any](v T) *T { return &v }
