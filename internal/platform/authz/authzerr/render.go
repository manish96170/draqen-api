// Package authzerr adapts apperr to authz.ErrorRenderer (apperr imports authz, so authz cannot import apperr).
//
// Owner feature: F00. Implemented by U10; additive, not in the F00 spec (owner question in the U10 PR).
package authzerr

import (
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

// Renderer is the authz.ErrorRenderer backed by apperr.
type Renderer struct{}

var _ authz.ErrorRenderer = Renderer{}

// NotFound is the hide answer; the entity name is generic so a hidden resource looks like a missing one.
func (Renderer) NotFound() error { return apperr.NotFound("resource") }

func (Renderer) Forbidden(d authz.Decision) error { return apperr.Forbidden(d) }

func (Renderer) ForbiddenExplained(d authz.Decision) error { return apperr.ForbiddenExplained(d) }

func (Renderer) EntitlementRequired(feature string) error { return apperr.EntitlementRequired(feature) }

func (Renderer) SettingDisabled(setting string) error {
	e := apperr.New(apperr.CodeSettingDisabled, "")
	e.Extensions = map[string]any{"setting": setting}
	return e
}
