package views

import (
	"context"
	"reflect"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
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
	if v.IsSystem {
		return View{}, systemImmutable()
	}
	if in.ExpectedVersion == 0 {
		return View{}, apperr.Validation(apperr.FieldError{Path: "expected_version", Code: "required", Message: "expected_version is required."})
	}
	if v.Version != in.ExpectedVersion {
		return View{}, apperr.Conflict(v)
	}
	before := v
	v, ver, err := s.updatedView(ctx, a, v, in)
	if err != nil {
		return View{}, err
	}
	var out View
	var wrote bool
	err = s.tx.InTx(ctx, a, func(ctx context.Context, tx db.Tx, emit events.Emitter) error {
		out, wrote, err = s.store.Update(ctx, tx, a, v, ver, in.ExpectedVersion)
		if err != nil || !wrote {
			return err
		}
		if err = emit.Emit(ctx, updated(out, changedFields(before, out), versionNumber(ver), auditForUpdate(before, out))); err != nil {
			return err
		}
		if narrows(before, out) {
			return emit.Emit(ctx, revoked(before, out))
		}
		return nil
	})
	if err != nil {
		return View{}, err
	}
	if !wrote {
		current, getErr := s.store.Get(ctx, a, in.ID, false)
		if getErr != nil {
			return View{}, getErr
		}
		return View{}, apperr.Conflict(current)
	}
	return out, nil
}

func narrows(before, after View) bool {
	return before.Scope != after.Scope && after.Scope != ScopeWorkspace
}

func changedFields(before, after View) []string {
	changed := make([]string, 0, 5)
	if before.Name != after.Name {
		changed = append(changed, "name")
	}
	if before.Scope != after.Scope || before.TeamID != after.TeamID {
		changed = append(changed, "scope")
	}
	if before.SortKey != after.SortKey {
		changed = append(changed, "sort_key")
	}
	if !reflect.DeepEqual(before.Filter, after.Filter) {
		changed = append(changed, "filter")
	}
	if !reflect.DeepEqual(before.Display, after.Display) {
		changed = append(changed, "display")
	}
	return changed
}

func versionNumber(v *Version) int {
	if v == nil {
		return 0
	}
	return v.Number
}

func auditForUpdate(View, View) *events.AuditRow { return auditLog(EventUpdated) }

func (s *Service) updatedView(ctx context.Context, a reqctx.Actor, v View, in UpdateInput) (View, *Version, error) {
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
			return View{}, nil, filterProblems(ps)
		}
		v.Filter = n.AST
		if err := storedFilterOK(v.Filter); err != nil {
			return View{}, nil, err
		}
		changed = true
	}
	if in.Scope != nil {
		if err := s.authz.Require(ctx, a, "view.create.shared", authz.Scope{}, false); err != nil {
			return View{}, nil, err
		}
		v.Scope = *in.Scope
		v.TeamID = uuidValue(in.TeamID)
	}
	if in.SortKey != nil {
		v.SortKey = *in.SortKey
	}
	if err := validateView(v); err != nil {
		return View{}, nil, err
	}
	v.Version++
	var ver *Version
	if changed {
		v.LastVersionNo++
		x := versioned(v, a)
		ver = &x
	}
	return v, ver, nil
}

func uuidValue(p *uuid.UUID) uuid.UUID {
	if p == nil {
		return uuid.Nil
	}
	return *p
}
