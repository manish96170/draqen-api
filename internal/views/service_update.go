package views

import (
	"context"
	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func (s *Service) Update(ctx context.Context, a reqctx.Actor, in UpdateInput) (View, error) {
	if err := s.authz.Require(ctx, a, "view.edit", authz.Scope{}, false); err != nil {
		return View{}, err
	}
	v, err := s.store.Get(ctx, a, in.ID, false)
	if err != nil {
		return View{}, err
	}
	if err = canEdit(v, a); err != nil {
		return View{}, err
	}
	if in.ExpectedVersion == 0 {
		return View{}, apperr.Validation(apperr.FieldError{Path: "expected_version", Code: "required", Message: "expected_version is required."})
	}
	if v.Version != in.ExpectedVersion {
		return View{}, apperr.Conflict(v)
	}
	changed := false
	if in.Name != nil {
		v.Name = *in.Name
		changed = true
	}
	if in.Display != nil {
		v.Display = *in.Display
		changed = true
	}
	if in.Filter != nil {
		n, ps := filter.Validate(filter.Ctx{MemberType: string(a.MemberType)}, v.Entity, *in.Filter)
		if len(ps) != 0 {
			return View{}, filterProblems(ps)
		}
		v.Filter = n.AST
		changed = true
	}
	if in.Scope != nil {
		if err = s.authz.Require(ctx, a, "view.create.shared", authz.Scope{}, false); err != nil {
			return View{}, err
		}
		v.Scope = *in.Scope
		v.TeamID = uuidValue(in.TeamID)
	}
	if in.SortKey != nil {
		v.SortKey = *in.SortKey
	}
	v.Version++
	var ver *Version
	if changed {
		v.LastVersionNo++
		x := versioned(v, a)
		ver = &x
	}
	return s.store.Update(ctx, a, v, ver)
}

func uuidValue(p *uuid.UUID) uuid.UUID {
	if p == nil {
		return uuid.Nil
	}
	return *p
}
