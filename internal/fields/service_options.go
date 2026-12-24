package fields

import (
	"context"
	"regexp"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/fracindex"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var (
	optionKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	colorRe   = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

func ipath(i int, f string) string { return "options[" + itoa(i) + "]." + f }

// options validates a replace-set against the current options (nil for a new field) and returns the full resulting list: kept and new
// options in input order with fresh sort keys, then every current option the input omits, archived (RULE-41). It never deletes a row.
func (s *Service) options(d Def, cur []Option, in []OptionInput) ([]Option, error) {
	if len(in) > MaxOptions {
		return nil, invalid("options", "too_many_items", "At most 200 options.")
	}
	byID, byKey := map[uuid.UUID]Option{}, map[string]Option{}
	for _, o := range cur {
		byID[o.ID], byKey[o.Key] = o, o
	}
	seenID, seenKey := map[uuid.UUID]bool{}, map[string]bool{}
	var out []Option
	for i, oi := range in {
		if !optionKey.MatchString(oi.Key) {
			return nil, invalid(ipath(i, "key"), "invalid", "The key is a slug.")
		}
		if err := checkI18n(ipath(i, "label_i18n"), oi.LabelI18n, true); err != nil {
			return nil, err
		}
		if oi.Color != nil && !colorRe.MatchString(*oi.Color) {
			return nil, invalid(ipath(i, "color"), "invalid", "Use #RRGGBB.")
		}
		o, err := pick(i, oi, byID, byKey)
		if err != nil {
			return nil, err
		}
		if seenKey[o.Key] || seenID[o.ID] {
			return nil, invalid(ipath(i, "key"), "duplicate", "Duplicate option.")
		}
		seenKey[o.Key], seenID[o.ID] = true, true
		o.LabelI18n, o.Color, o.ArchivedAt = oi.LabelI18n, oi.Color, nil
		out = append(out, o)
	}
	keys, err := fracindex.TryBetweenN("", "", len(out))
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].SortKey = keys[i]
	}
	return append(out, s.omitted(cur, seenID, out)...), nil
}

func pick(i int, oi OptionInput, byID map[uuid.UUID]Option, byKey map[string]Option) (Option, error) {
	if oi.ID != nil {
		o, ok := byID[*oi.ID]
		if !ok {
			return Option{}, invalid(ipath(i, "id"), "unknown_reference", "The option does not belong to this field.")
		}
		if o.Key != oi.Key {
			return Option{}, invalid(ipath(i, "key"), "invalid", "The key of an option never changes.")
		}
		return o, nil
	}
	if o, ok := byKey[oi.Key]; ok {
		return o, nil
	}
	return Option{ID: newID(), Key: oi.Key}, nil
}

func (s *Service) omitted(cur []Option, kept map[uuid.UUID]bool, _ []Option) []Option {
	var out []Option
	for _, o := range cur {
		if !kept[o.ID] {
			out = append(out, o)
		}
	}
	return out
}

// PutOptions is putFieldOptions: replaces the option list of a select field, keeping ids. The row is read and locked first, the version is
// checked after the permission and the epoch bump (lock order); the writes, the epoch bump and the event share the transaction.
func (s *Service) PutOptions(ctx context.Context, tx db.Tx, actor reqctx.Actor, id uuid.UUID, version int, in []OptionInput) (Def, error) {
	ws, err := wsOf(ctx, actor)
	if err != nil {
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
	m, err := s.d.Store.Options(ctx, tx, ws, []uuid.UUID{id})
	if err != nil {
		return Def{}, err
	}
	if d.Type != "select" || d.Archived {
		return Def{}, invalid("id", "invalid", "Only a live select field has options.")
	}
	if d.Version != version {
		return Def{}, conflictWith(d)
	}
	opts, err := s.options(d, m[id], in)
	if err != nil {
		return Def{}, err
	}
	now := clock.From(ctx).Now()
	for i := range opts {
		o := opts[i]
		if _, existed := find(m[id], o.ID); !existed {
			err = s.d.Store.InsertOption(ctx, tx, ws, id, o)
		} else {
			if wasOmitted(in, o) && o.ArchivedAt == nil {
				o.ArchivedAt = &now
				opts[i] = o
			}
			err = s.d.Store.UpdateOption(ctx, tx, ws, o)
		}
		if err != nil {
			return Def{}, err
		}
	}
	d.Options, d.Version, d.UpdatedAt = opts, d.Version+1, now
	if err = s.d.Store.Update(ctx, tx, ws, d); err != nil {
		return Def{}, err
	}
	return d, s.stage(ctx, tx, "field.updated", d, map[string]any{"options": true})
}

func find(l []Option, id uuid.UUID) (Option, bool) {
	for _, o := range l {
		if o.ID == id {
			return o, true
		}
	}
	return Option{}, false
}

func wasOmitted(in []OptionInput, o Option) bool {
	for _, i := range in {
		if i.Key == o.Key {
			return false
		}
	}
	return true
}
