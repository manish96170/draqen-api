package fieldcfg

import (
	"context"
	"encoding/json"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// VersionPage is one keyset page of versions, newest first.
type VersionPage struct {
	Nodes     []VersionRow
	EndCursor *string
	HasNext   bool
}

// Versions is listFieldConfigVersions. Without a cursor key the page cannot be signed and the answer is 503 (fail closed).
func (s *MatrixService) Versions(ctx context.Context, q db.Querier, a reqctx.Actor, c Sealer, first int, after string) (VersionPage, error) {
	ws, err := wsOf(ctx, a)
	if err != nil {
		return VersionPage{}, err
	}
	if c == nil {
		return VersionPage{}, apperr.New(apperr.CodeServiceUnavailable, "")
	}
	if first < 1 || first > 100 {
		return VersionPage{}, invalidAt("first", "invalid", "first is 1 to 100.")
	}
	before := 0
	if after != "" {
		raw, err := c.Open("fieldversions", []byte("fieldversions|"+ws.String()), after)
		if err != nil || json.Unmarshal(raw, &before) != nil || before < 1 {
			return VersionPage{}, invalidAt("after", "invalid", "The cursor is not valid.")
		}
	}
	rows, err := s.d.Domain.Store.Versions(ctx, q, ws, first+1, before)
	if err != nil {
		return VersionPage{}, err
	}
	if err = s.d.Authz.Require(ctx, a, AtomVersionRead, authzScope, false); err != nil {
		return VersionPage{}, err
	}
	p := VersionPage{Nodes: rows}
	if len(rows) > first {
		p.Nodes, p.HasNext = rows[:first], true
		raw, _ := json.Marshal(rows[first-1].Number)
		tok, err := c.Seal("fieldversions", []byte("fieldversions|"+ws.String()), raw)
		if err != nil {
			return VersionPage{}, err
		}
		p.EndCursor = &tok
	}
	if p.Nodes == nil {
		p.Nodes = []VersionRow{}
	}
	return p, nil
}

// Sealer signs and opens list cursors (*cursorkey.Ring).
type Sealer interface {
	Seal(purpose string, bind, payload []byte) (string, error)
	Open(purpose string, bind []byte, token string) ([]byte, error)
}
