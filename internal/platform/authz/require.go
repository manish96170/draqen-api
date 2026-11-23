package authz

import (
	"context"
	"errors"
	"reflect"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// ErrNoRenderer: Require denied and Deps.Errors is nil; the call still fails (never nil on a deny).
var ErrNoRenderer = errors.New("authz: Require cannot render a denial, Deps.Errors is nil")

// ErrRendererNil: Deps.Errors returned nil for a denial; the call still fails.
var ErrRendererNil = errors.New("authz: Deps.Errors returned a nil error for a denial")

// ErrorRenderer turns a denial into the application error. apperr imports authz, so authz cannot import apperr; the adapter is
// authzerr.Renderer. Additive, no spec for the Go type (owner question).
type ErrorRenderer interface {
	NotFound() error
	Forbidden(d Decision) error
	ForbiddenExplained(d Decision) error // only for holders of authz.explain.self
	EntitlementRequired(feature string) error
	SettingDisabled(setting string) error
}

// Require is Can plus the conversion of a deny: 404 when hide, entitlement_required and setting_disabled with their extension, else
// 403, with extensions.why only when the actor holds authz.explain.self.
func (e *engine) Require(ctx context.Context, actor reqctx.Actor, atom string, res Scope, hide bool) error {
	d, err := e.Can(ctx, actor, atom, res)
	if err != nil {
		return err
	}
	if d.Allow {
		return nil
	}
	if e.d.Errors == nil {
		return ErrNoRenderer
	}
	switch {
	case hide:
		return denied(e.d.Errors.NotFound())
	case d.Reason == "entitlement_required":
		return denied(e.d.Errors.EntitlementRequired(d.Feature))
	case d.Reason == "setting_disabled":
		return denied(e.d.Errors.SettingDisabled(d.Setting))
	}
	if s, _, err := e.decide(ctx, actor, "authz.explain.self", Scope{}); err == nil && s.Allow {
		return denied(e.d.Errors.ForbiddenExplained(d))
	}
	return denied(e.d.Errors.Forbidden(d))
}

// denied guarantees a denial is never converted to success: a renderer that returns nil (or a typed nil) yields ErrRendererNil.
func denied(err error) error {
	if err == nil {
		return ErrRendererNil
	}
	if v := reflect.ValueOf(err); v.Kind() == reflect.Pointer && v.IsNil() {
		return ErrRendererNil
	}
	return err
}
