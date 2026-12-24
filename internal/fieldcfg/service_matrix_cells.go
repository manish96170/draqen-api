package fieldcfg

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// CellsInput is the body of putFieldConfigCells. ExpectedDraftVersion 0 means "the current one"; the version check under the row lock still guards.
type CellsInput struct {
	ExpectedDraftVersion int
	Scope                ScopeRef
	Cells                []CellPatch
}

// DraftResult is MatrixDraftResult. Draft is nil after a direct publish.
type DraftResult struct {
	Draft      *DraftRef
	Published  bool
	Version    int
	Validation Report
}

func staleDraft(d DraftInfo) error {
	e := apperr.Conflict(map[string]any{"version": d.Version, "draft_id": d.ID})
	e.Cause = config.ErrStaleVersion
	return e
}

// base is the document the patch applies to: the open draft, else the live rows.
func (s *MatrixService) base(ctx context.Context, q db.Querier, ws uuid.UUID) (Doc, DraftInfo, bool, error) {
	dr, found, err := s.d.Domain.Store.DraftOf(ctx, q, ws)
	if err != nil {
		return Doc{}, dr, false, err
	}
	if found {
		d, err := DecodeDoc(dr.Doc)
		return d, dr, true, err
	}
	d, err := s.liveDoc(ctx, q, ws)
	return d, dr, false, err
}

// PutCells is putFieldConfigCells (RULE-55, 57). With draft_publish the patch lands in the shared draft; below it the patch is validated and
// published in this transaction and no draft is kept, a validation error leaves nothing changed. Reads come first, then the one authz call.
func (s *MatrixService) PutCells(ctx context.Context, tx db.Tx, a reqctx.Actor, in CellsInput) (DraftResult, error) {
	if s.d.Engine == nil {
		return DraftResult{}, ErrNoEngine
	}
	ws, err := wsOf(ctx, a)
	if err != nil {
		return DraftResult{}, err
	}
	if err = in.Scope.Check(); err != nil {
		return DraftResult{}, err
	}
	st := s.d.Domain.Store
	defs, err := st.Defs(ctx, tx, ws)
	if err != nil {
		return DraftResult{}, err
	}
	okScope, err := st.ScopeExists(ctx, tx, ws, in.Scope)
	if err != nil {
		return DraftResult{}, err
	}
	base, dr, hasDraft, err := s.base(ctx, tx, ws)
	if err != nil {
		return DraftResult{}, err
	}
	staged := s.d.Entitlements.Has(ctx, ws, s.d.Domain.EntitlementKey())
	if in.ExpectedDraftVersion != 0 && hasDraft && in.ExpectedDraftVersion != dr.Version {
		return DraftResult{}, staleDraft(dr)
	}
	next, err := ApplyCells(base, in.Scope, in.Cells, envOf(defs))
	if err != nil {
		return DraftResult{}, err
	}
	rep, err := s.d.Domain.Report(ctx, tx, ws, next)
	if err != nil {
		return DraftResult{}, err
	}
	live, err := s.liveDoc(ctx, tx, ws)
	if err != nil {
		return DraftResult{}, err
	}
	if err = s.d.Authz.Require(ctx, a, AtomConfigEdit, authzScope, false); err != nil {
		return DraftResult{}, err
	}
	if !okScope {
		return DraftResult{}, apperr.NotFound("scope")
	}
	raw, err := EncodeDoc(next)
	if err != nil {
		return DraftResult{}, err
	}
	if !staged {
		return s.direct(ctx, tx, a, raw, rep, hasDraft)
	}
	return s.stage(ctx, tx, a, in, raw, rep, live, next)
}

// stage saves the document into the shared draft under the editor version check (RULE-55).
func (s *MatrixService) stage(ctx context.Context, tx db.Tx, a reqctx.Actor, in CellsInput, raw []byte, rep Report, live, next Doc) (DraftResult, error) {
	d, err := s.d.Engine.Open(ctx, tx, subject(), a.UserID)
	if err != nil {
		return DraftResult{}, err
	}
	if in.ExpectedDraftVersion != 0 && in.ExpectedDraftVersion != d.Version {
		return DraftResult{}, staleDraft(DraftInfo{ID: d.ID, Version: d.Version})
	}
	saved, err := s.d.Engine.Save(ctx, tx, d.ID, raw, d.Version, a.UserID)
	if err != nil {
		return DraftResult{}, err
	}
	return DraftResult{Draft: &DraftRef{ID: saved.ID, Version: saved.Version, ChangedCells: ChangedCells(live, next)}, Validation: rep}, nil
}

// direct is the path below the draft_publish plan: an open draft (left by a plan change) is refused, the shared draft is the one place edits go.
func (s *MatrixService) direct(ctx context.Context, tx db.Tx, a reqctx.Actor, raw []byte, rep Report, hasDraft bool) (DraftResult, error) {
	if hasDraft {
		e := apperr.Conflict(nil)
		e.Cause = config.ErrDraftExists
		return DraftResult{}, e
	}
	if !rep.OK() {
		return DraftResult{}, reportError(rep)
	}
	v, err := s.d.Engine.DirectPublish(ctx, tx, subject(), raw, a.UserID)
	if err != nil {
		return DraftResult{}, err
	}
	return DraftResult{Published: true, Version: v.Number, Validation: rep}, nil
}

func reportError(rep Report) error {
	f := make([]apperr.FieldError, 0, len(rep.Errors))
	for _, i := range rep.Errors {
		f = append(f, apperr.FieldError{Path: i.Path, Code: i.Code, Message: i.Code})
	}
	e := apperr.Validation(f...)
	e.Status = 422
	return e
}

// Validate is validateFieldConfigDraft: the report of the open draft (or of the live rows when there is none).
func (s *MatrixService) Validate(ctx context.Context, q db.Querier, a reqctx.Actor) (Report, error) {
	ws, err := wsOf(ctx, a)
	if err != nil {
		return Report{}, err
	}
	doc, _, _, err := s.base(ctx, q, ws)
	if err != nil {
		return Report{}, err
	}
	rep, err := s.d.Domain.Report(ctx, q, ws, doc)
	if err != nil {
		return Report{}, err
	}
	return rep, s.d.Authz.Require(ctx, a, AtomConfigEdit, authzScope, false)
}
