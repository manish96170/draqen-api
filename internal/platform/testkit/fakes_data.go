package testkit

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

var (
	_ settings.Registry         = (*SettingsRegistry)(nil)
	_ settings.Service          = (*Settings)(nil)
	_ visibility.Composer       = (*Composer)(nil)
	_ visibility.LayerProvider  = (*Layer)(nil)
	_ visibility.CustomerFilter = (*CustomerFilter)(nil)
	_ sqlb.Fragment             = Fragment("")
	_ config.Engine             = (*ConfigEngine)(nil)
	_ config.Domain             = (*ConfigDomain)(nil)
)

// Fragment is a constant SQL fragment; "" means TRUE.
type Fragment string

func (f Fragment) Write(*sqlb.Builder) string { return string(f) }

type SettingsRegistry struct {
	Defs map[settings.Key]*settings.Def
}

func (r *SettingsRegistry) Def(k settings.Key) (*settings.Def, bool) {
	d, ok := r.Defs[k]
	return d, ok
}

func (r *SettingsRegistry) All() []*settings.Def {
	out := make([]*settings.Def, 0, len(r.Defs))
	for _, d := range r.Defs {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// Settings resolves from an in-memory map of defaults.
type Settings struct {
	Values map[settings.Key]json.RawMessage
}

func (s *Settings) Resolve(_ context.Context, _ db.Querier, _ uuid.UUID, k settings.Key, _ settings.Context) (settings.Resolved, error) {
	return settings.Resolved{Key: k, Value: s.Values[k], Default: s.Values[k]}, nil
}

func (s *Settings) Set(context.Context, db.Tx, uuid.UUID, settings.Key, settings.Source, json.RawMessage, uuid.UUID) error {
	return nil
}

func (s *Settings) Reset(context.Context, db.Tx, uuid.UUID, settings.Key, settings.Source, uuid.UUID) error {
	return nil
}

func (s *Settings) Lock(context.Context, db.Tx, uuid.UUID, settings.Key, settings.Source, bool, uuid.UUID) error {
	return nil
}

func (s *Settings) DeleteScope(context.Context, db.Tx, uuid.UUID, string, uuid.UUID) error {
	return nil
}

func (s *Settings) ListScope(context.Context, db.Querier, uuid.UUID, settings.Source) ([]settings.Resolved, error) {
	return nil, nil
}

// Composer fails closed: unless Workspace is set it returns the deny-all Composed. With Workspace set it admits the live rows of that
// workspace in the table aliased Alias (default "t"); the predicate is built by visibility.TestOnlyWorkspace, never from caller text.
type Composer struct {
	Workspace uuid.UUID
	Alias     string
}

func (c *Composer) Compose(context.Context, db.Querier, visibility.Request) (visibility.Composed, error) {
	if c.Workspace == uuid.Nil {
		return visibility.TestOnlyDeny(), nil
	}
	al := c.Alias
	if al == "" {
		al = "t"
	}
	return visibility.TestOnlyWorkspace(c.Workspace, al), nil
}

type Layer struct {
	L visibility.Layer
	E []visibility.Entity
}

func (l *Layer) Layer() visibility.Layer       { return l.L }
func (l *Layer) Entities() []visibility.Entity { return l.E }

func (l *Layer) Fragment(context.Context, db.Querier, visibility.Request, *authz.ActorSnapshot) (sqlb.Fragment, visibility.Meta, error) {
	return Fragment(""), visibility.Meta{Trivial: true}, nil
}

type CustomerFilter struct{}

func (CustomerFilter) Fragment(context.Context, db.Querier, uuid.UUID, string) (sqlb.Fragment, error) {
	return Fragment(""), nil
}
