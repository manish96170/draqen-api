package fields

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const cursorPurpose = "fields"

type cursor struct {
	S string    `json:"s"`
	I uuid.UUID `json:"i"`
}

func bind(ws uuid.UUID, in ListQuery) []byte {
	b := "fields|" + ws.String() + "|" + in.EntityType + "|"
	if in.IncludeArchived {
		b += "a"
	}
	return []byte(b)
}

// List is listFields: the built-in registry (kind builtin, first page only) and the custom and role fields by sort key, in sealed keyset pages.
// Without a cursor key the page cannot be signed and the answer is 503 (fail closed).
func (s *Service) List(ctx context.Context, q db.Querier, actor reqctx.Actor, in ListQuery) (Page, error) {
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return Page{}, err
	}
	if s.d.Cursors == nil {
		return Page{}, apperr.New(apperr.CodeServiceUnavailable, "")
	}
	if in.Kind != "" && in.Kind != KindBuiltin && in.Kind != KindCustom && in.Kind != KindRole {
		return Page{}, invalid("kind", "invalid_enum", "Use builtin, custom or role.")
	}
	if in.EntityType == "" {
		in.EntityType = "issue"
	}
	if in.EntityType != "issue" && in.EntityType != "project" {
		return Page{}, invalid("entity_type", "invalid_enum", "Use issue or project.")
	}
	if in.First < 1 || in.First > 250 {
		return Page{}, invalid("first", "invalid", "first is 1 to 250.")
	}
	var cur cursor
	if in.After != "" {
		raw, err := s.d.Cursors.Open(cursorPurpose, bind(ws, in), in.After)
		if err != nil || json.Unmarshal(raw, &cur) != nil || cur.I == uuid.Nil {
			return Page{}, invalid("after", "invalid", "The cursor is not valid.")
		}
	}
	page, err := s.page(ctx, q, ws, in, cur)
	if err != nil {
		return Page{}, err
	}
	if err = s.d.Authz.Require(ctx, actor, AtomRead, authz.Scope{}, true); err != nil {
		return Page{}, err
	}
	return page, nil
}

func (s *Service) page(ctx context.Context, q db.Querier, ws uuid.UUID, in ListQuery, cur cursor) (Page, error) {
	var nodes []Def
	if in.After == "" && in.EntityType == "issue" && (in.Kind == "" || in.Kind == KindBuiltin) {
		nodes = builtins()
	}
	if in.Kind != KindBuiltin {
		rows, err := s.d.Store.List(ctx, q, ws, in, cur.S, cur.I, in.First+1)
		if err != nil {
			return Page{}, err
		}
		nodes = append(nodes, rows...)
	}
	p := Page{Nodes: nodes}
	if len(custom(nodes)) > in.First {
		cs := custom(nodes)
		last := cs[in.First-1]
		tok, err := s.seal(ws, in, last)
		if err != nil {
			return Page{}, err
		}
		p.PageInfo = PageInfo{HasNextPage: true, EndCursor: &tok}
		p.Nodes = append(builtinsOf(nodes), cs[:in.First]...)
	}
	if p.Nodes == nil {
		p.Nodes = []Def{}
	}
	return p, s.attachOptions(ctx, q, ws, p.Nodes)
}

func custom(n []Def) []Def {
	var out []Def
	for _, d := range n {
		if d.Kind != KindBuiltin {
			out = append(out, d)
		}
	}
	return out
}

func builtinsOf(n []Def) []Def {
	var out []Def
	for _, d := range n {
		if d.Kind == KindBuiltin {
			out = append(out, d)
		}
	}
	return out
}

func (s *Service) seal(ws uuid.UUID, in ListQuery, last Def) (string, error) {
	raw, _ := json.Marshal(cursor{S: last.SortKey, I: *last.ID})
	return s.d.Cursors.Seal(cursorPurpose, bind(ws, in), raw)
}

func (s *Service) attachOptions(ctx context.Context, q db.Querier, ws uuid.UUID, nodes []Def) error {
	var ids []uuid.UUID
	for _, d := range nodes {
		if d.ID != nil && d.Type == "select" {
			ids = append(ids, *d.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	m, err := s.d.Store.Options(ctx, q, ws, ids)
	if err != nil {
		return err
	}
	for i := range nodes {
		if nodes[i].ID != nil {
			nodes[i].Options = m[*nodes[i].ID]
		}
	}
	return nil
}

func builtins() []Def {
	var out []Def
	for i, b := range fieldcfg.Registry() {
		out = append(out, Def{Field: fieldcfg.BuiltinRef(b.Key), Kind: KindBuiltin, Key: b.Key, Type: b.Type, EntityType: "issue",
			NameI18n: map[string]string{"en": b.Key}, TypeConfig: json.RawMessage(`{}`), SchemaVersion: 1, SortKey: itoa(1000 + i), Version: 1})
	}
	return out
}
