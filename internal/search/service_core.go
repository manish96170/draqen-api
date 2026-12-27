package search

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// Service compiles issue search through the platform visibility composer. It
// deliberately has no fallback path when visibility is unavailable.
type Service struct{ Visibility visibility.Composer }

func (s Service) Plan(ctx context.Context, q db.Querier, actor reqctx.Actor, in Request) (IssuePlan, error) {
	if actor.WorkspaceID == uuid.Nil {
		return IssuePlan{}, ErrNoWorkspace
	}
	if s.Visibility == nil {
		return IssuePlan{}, ErrNoVisibility
	}
	n, err := in.pageSize()
	if err != nil {
		return IssuePlan{}, err
	}
	ts, err := BuildTSQuery(in.Query, in.Quick)
	if err != nil {
		return IssuePlan{}, err
	}
	comp, err := s.Visibility.Compose(ctx, q, visibility.Request{Actor: actor, Atom: "issue.read", Entity: "issue", Alias: "i", Mode: visibility.Search})
	if err != nil {
		return IssuePlan{}, err
	}
	vis, err := filter.FromComposed(comp)
	if err != nil {
		return IssuePlan{}, err
	}
	ast := in.Filter
	if ast == nil {
		ast = filter.AST{}
	}
	viewer := filter.Viewer{}
	if actor.UserID != uuid.Nil {
		viewer.UserID = actor.UserID.String()
	}
	norm := filter.Normalize(ast)
	compiled, err := filter.Compile(ctx, filter.CompileCtx{WorkspaceID: actor.WorkspaceID, Access: filter.Ctx{MemberType: string(actor.MemberType)}, Viewer: viewer}, filter.EntityIssue, filter.Normalized{AST: norm, Hash: filter.Hash(norm)}, vis)
	if err != nil {
		return IssuePlan{}, err
	}
	return BuildIssuePlan(compiled, ts, in.Quick, n, nil)
}
