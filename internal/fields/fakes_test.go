package fields_test

import (
	"context"
	"sort"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fields"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var ws = uuid.MustParse("018f3a52-6c1d-7b2e-9a40-3d5f7e1c2b01")

type gate struct {
	authz.Authorizer
	deny map[string]bool
	seen []string
}

func (g *gate) Require(_ context.Context, _ reqctx.Actor, atom string, _ authz.Scope, _ bool) error {
	g.seen = append(g.seen, atom)
	if g.deny[atom] {
		return errDenied
	}
	return nil
}

type denied struct{}

func (denied) Error() string { return "denied" }

var errDenied = denied{}

type mem struct {
	defs   map[uuid.UUID]fields.Def
	opts   map[uuid.UUID][]fields.Option
	locked map[uuid.UUID]bool
	values int
	bumps  int
	events []string
	limit  error
}

func newMem() *mem {
	return &mem{defs: map[uuid.UUID]fields.Def{}, opts: map[uuid.UUID][]fields.Option{}, locked: map[uuid.UUID]bool{}}
}

func (m *mem) Get(_ context.Context, _ db.Querier, w, id uuid.UUID, _ bool) (fields.Def, error) {
	d, ok := m.defs[id]
	if !ok || w != ws {
		return fields.Def{}, fields.ErrNotFound
	}
	return d, nil
}

func (m *mem) List(_ context.Context, _ db.Querier, _ uuid.UUID, in fields.ListQuery, as string, _ uuid.UUID, limit int) ([]fields.Def, error) {
	var out []fields.Def
	for _, d := range m.defs {
		if (d.Archived && !in.IncludeArchived) || d.EntityType != in.EntityType || (as != "" && d.SortKey <= as) {
			continue
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SortKey < out[j].SortKey })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *mem) CountLive(context.Context, db.Querier, uuid.UUID) (int, error) {
	n := 0
	for _, d := range m.defs {
		if !d.Archived {
			n++
		}
	}
	return n, nil
}

func (m *mem) LastSortKey(context.Context, db.Querier, uuid.UUID) (string, error) {
	last := ""
	for _, d := range m.defs {
		last = max(last, d.SortKey)
	}
	return last, nil
}

func (m *mem) Insert(_ context.Context, _ db.Querier, _, _ uuid.UUID, d fields.Def) (bool, error) {
	for _, x := range m.defs {
		if x.Key == d.Key {
			return false, nil
		}
	}
	m.defs[*d.ID] = d
	return true, nil
}

func (m *mem) Update(_ context.Context, _ db.Querier, _ uuid.UUID, d fields.Def) error {
	m.defs[*d.ID] = d
	return nil
}

func (m *mem) SetArchived(_ context.Context, _ db.Querier, _, id uuid.UUID, a bool) error {
	d := m.defs[id]
	d.Archived = a
	m.defs[id] = d
	return nil
}

func (m *mem) Options(_ context.Context, _ db.Querier, _ uuid.UUID, ids []uuid.UUID) (map[uuid.UUID][]fields.Option, error) {
	out := map[uuid.UUID][]fields.Option{}
	for _, id := range ids {
		out[id] = append([]fields.Option(nil), m.opts[id]...)
	}
	return out, nil
}

func (m *mem) InsertOption(_ context.Context, _ db.Querier, _, f uuid.UUID, o fields.Option) error {
	m.opts[f] = append(m.opts[f], o)
	return nil
}

func (m *mem) UpdateOption(_ context.Context, _ db.Querier, _ uuid.UUID, o fields.Option) error {
	for f, l := range m.opts {
		for i := range l {
			if l[i].ID == o.ID {
				m.opts[f][i] = o
			}
		}
	}
	return nil
}

func (m *mem) LockingJob(_ context.Context, _ db.Querier, _, id uuid.UUID) (*uuid.UUID, error) {
	if m.locked[id] {
		j := uuid.New()
		return &j, nil
	}
	return nil, nil
}

func (m *mem) CountValues(context.Context, db.Querier, uuid.UUID, fields.Def, int) (int, error) {
	return m.values, nil
}

func (m *mem) References(context.Context, db.Querier, uuid.UUID, uuid.UUID, int) ([]fields.Reference, error) {
	return nil, nil
}

func (m *mem) Layers(context.Context, db.Querier, uuid.UUID, uuid.UUID, int) ([]fields.Layer, error) {
	return nil, nil
}

func (m *mem) Bump(context.Context, db.Tx, uuid.UUID) error { m.bumps++; return nil }

func (m *mem) Emit(_ context.Context, _ db.Tx, ev events.Event) error {
	m.events = append(m.events, ev.Type)
	return nil
}

func (m *mem) CheckLimit(context.Context, uuid.UUID, string, int64, int64) error { return m.limit }

type sealer struct{}

func (sealer) Seal(_ string, _, p []byte) (string, error)        { return string(p), nil }
func (sealer) Open(_ string, _ []byte, t string) ([]byte, error) { return []byte(t), nil }
