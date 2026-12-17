package publish

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// MaxPage is the largest page of the version list.
const MaxPage = 100

// ListVersions returns one page of the published versions of a workflow, newest first (config.version.read). before is the number of the last
// version of the previous page, 0 for the first page.
func (s *Service) ListVersions(ctx context.Context, q db.Querier, actor reqctx.Actor, wf uuid.UUID, first, before int) (VersionPage, error) {
	if err := s.authz.Require(ctx, actor, "config.version.read", authz.Scope{}, false); err != nil {
		return VersionPage{}, err
	}
	ws, err := s.workspace(ctx)
	if err != nil {
		return VersionPage{}, err
	}
	if first < 1 || first > MaxPage || before < 0 {
		return VersionPage{}, apperr.Validation(apperr.FieldError{Path: "/first", Code: "workflow.page_invalid", Message: "validation.workflow.page_invalid"})
	}
	if err := s.exists(ctx, q, ws, wf); err != nil {
		return VersionPage{}, err
	}
	return s.store.Versions(ctx, q, ws, wf, first, before)
}

// GetVersion returns one version with its snapshot (config.version.read); an unknown number or workflow is 404.
func (s *Service) GetVersion(ctx context.Context, q db.Querier, actor reqctx.Actor, wf uuid.UUID, number int) (VersionRow, error) {
	if err := s.authz.Require(ctx, actor, "config.version.read", authz.Scope{}, false); err != nil {
		return VersionRow{}, err
	}
	ws, err := s.workspace(ctx)
	if err != nil {
		return VersionRow{}, err
	}
	v, ok, err := s.store.Version(ctx, q, ws, wf, number)
	if err != nil {
		return VersionRow{}, err
	}
	if !ok {
		return VersionRow{}, apperr.NotFound("config_version")
	}
	return v, nil
}
