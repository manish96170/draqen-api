package views

import (
	"context"
	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func (s *Service) Versions(ctx context.Context, a reqctx.Actor, id uuid.UUID, p PageRequest) ([]Version, error) {
	if err := s.authz.Require(ctx, a, "view.read", authz.Scope{}, false); err != nil {
		return nil, err
	}
	if err := pageOK(p); err != nil {
		return nil, err
	}
	if _, err := s.store.Get(ctx, a, id, false); err != nil {
		return nil, err
	}
	return s.store.Versions(ctx, a, id, p)
}

func (s *Service) RestoreVersion(ctx context.Context, a reqctx.Actor, id uuid.UUID, no, expected int) (View, error) {
	if err := s.authz.Require(ctx, a, "view.version.restore", authz.Scope{}, false); err != nil {
		return View{}, err
	}
	v, err := s.store.Get(ctx, a, id, false)
	if err != nil {
		return View{}, err
	}
	if err = canEdit(v, a); err != nil {
		return View{}, err
	}
	if expected == 0 {
		return View{}, apperr.Validation(apperr.FieldError{Path: "expected_version", Code: "required", Message: "expected_version is required."})
	}
	if v.IsSystem {
		return View{}, systemImmutable()
	}
	if v.Version != expected {
		return View{}, apperr.Conflict(v)
	}
	h, err := s.store.Version(ctx, a, id, no)
	if err != nil {
		return View{}, err
	}
	v.Name, v.Filter, v.Display = h.Name, h.Filter, h.Display
	if err = storedFilterOK(v.Filter); err != nil {
		return View{}, err
	}
	if err = validateView(v); err != nil {
		return View{}, err
	}
	v.Version++
	v.LastVersionNo++
	x := versioned(v, a)
	out, updated, err := s.store.Update(ctx, a, v, &x, expected)
	if err != nil {
		return View{}, err
	}
	if !updated {
		current, getErr := s.store.Get(ctx, a, id, false)
		if getErr != nil {
			return View{}, getErr
		}
		return View{}, apperr.Conflict(current)
	}
	if err := s.emitAfterCommit(ctx, versionRestored(out, x.Number)); err != nil {
		return View{}, err
	}
	return out, nil
}
