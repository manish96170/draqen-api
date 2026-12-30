package article

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// grants is a fake authorizer: the atoms an actor holds. kb.author is own_only like the catalogue: it counts only for the creator of the scope.
type grants struct {
	authz.Authorizer
	atoms map[string]bool
}

func (g grants) Can(_ context.Context, a reqctx.Actor, atom string, sc authz.Scope) (authz.Decision, error) {
	ok := g.atoms[atom]
	if atom == AtomAuthor {
		ok = ok && sc.Attrs.CreatorID == a.UserID
	}
	return authz.Decision{Allow: ok}, nil
}

func (g grants) Require(ctx context.Context, a reqctx.Actor, atom string, sc authz.Scope, _ bool) error {
	if d, _ := g.Can(ctx, a, atom, sc); !d.Allow {
		return forbidden()
	}
	return nil
}

// vstore is an in-memory VersionStore, keyed like the SQL: workspace, article, number.
type vstore struct {
	Store
	mu       sync.Mutex
	articles map[[2]uuid.UUID]Article // (ws, id); a deleted article is absent
	versions map[[2]uuid.UUID][]Version
	reads    int
}

func (s *vstore) LiveArticle(_ context.Context, _ db.Querier, ws, id uuid.UUID) (Article, error) {
	a, ok := s.articles[[2]uuid.UUID{ws, id}]
	if !ok {
		return Article{}, kb.NotFound("article")
	}
	return a, nil
}

func (s *vstore) PeekArticle(_ context.Context, _ db.Querier, ws, id uuid.UUID) (Peek, error) {
	if _, ok := s.articles[[2]uuid.UUID{ws, id}]; !ok {
		return Peek{}, kb.NotFound("article")
	}
	return Peek{Language: "en"}, nil
}

func (s *vstore) GetForUpdate(_ context.Context, _ db.Querier, ws, id uuid.UUID) (Article, error) {
	a, ok := s.articles[[2]uuid.UUID{ws, id}]
	if !ok {
		return Article{}, kb.NotFound("article")
	}
	a.WorkspaceID, a.Version, a.Language = ws, 1, "en"
	return a, nil
}

func (s *vstore) ListVersions(_ context.Context, _ db.Querier, ws, art uuid.UUID, before, limit int) (out []Version, _ error) {
	vs := s.versions[[2]uuid.UUID{ws, art}]
	for i := len(vs) - 1; i >= 0 && len(out) < limit; i-- {
		if before == 0 || vs[i].VersionNo < before {
			v := vs[i]
			v.Body = nil
			out = append(out, v)
		}
	}
	return out, nil
}

func (s *vstore) GetVersion(_ context.Context, _ db.Querier, ws, art uuid.UUID, no int) (Version, error) {
	s.mu.Lock()
	s.reads++
	s.mu.Unlock()
	for _, v := range s.versions[[2]uuid.UUID{ws, art}] {
		if v.VersionNo == no {
			return v, nil
		}
	}
	return Version{}, VersionNotFound()
}

type vrig struct {
	svc   *Service
	st    *vstore
	ws    uuid.UUID
	owner reqctx.Actor
	art   uuid.UUID
}

func body(blocks ...string) *Body {
	raw, _ := json.Marshal(json.RawMessage(`{"schema":1,"doc":{"type":"doc","content":[` + strings.Join(blocks, ",") + `]}}`))
	return &Body{JSON: raw}
}

func para(s string) string {
	b, _ := json.Marshal(s)
	return `{"type":"paragraph","content":[{"type":"text","text":` + string(b) + `}]}`
}

// newVRig seeds one workspace with one article created by owner and nVersions versions numbered 1..n (title "v<no>").
func newVRig(t *testing.T, atoms map[string]bool, nVersions int) *vrig {
	t.Helper()
	ws, art, owner := uuid.New(), uuid.New(), uuid.New()
	st := &vstore{articles: map[[2]uuid.UUID]Article{{ws, art}: liveArticle(art, &owner)}, versions: map[[2]uuid.UUID][]Version{}}
	for i := 1; i <= nVersions; i++ {
		st.versions[[2]uuid.UUID{ws, art}] = append(st.versions[[2]uuid.UUID{ws, art}],
			Version{ID: uuid.New(), VersionNo: i, State: "draft", Title: "v" + string(rune('0'+i%10)), Body: body(para("p" + string(rune('a'+i%26)))), CreatedAt: time.Unix(int64(i), 0)})
	}
	ring, _ := cursorkey.New([]byte(strings.Repeat("k", 32)))
	svc, err := New(&testkit.DB{}, grants{atoms: atoms}, st, uuid.New, ring,
		PublishDeps{Settings: StaticSettings{}, Entitlements: AllowAll{}, URLs: PathURLs{}, Reviewers: StaticReviewers{}})
	if err != nil {
		t.Fatal(err)
	}
	return &vrig{svc: svc, st: st, ws: ws, art: art, owner: reqctx.Actor{WorkspaceID: ws, UserID: owner, ActorID: owner, MemberType: "internal"}}
}

func (r *vrig) other() reqctx.Actor {
	u := uuid.New()
	return reqctx.Actor{WorkspaceID: r.ws, UserID: u, ActorID: u, MemberType: "internal"}
}

func liveArticle(id uuid.UUID, creator *uuid.UUID) (a Article) {
	a.ID, a.CreatedByID = id, creator
	return a
}
