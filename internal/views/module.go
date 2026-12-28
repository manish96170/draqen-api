package views

import (
	"errors"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var ErrBadDeps = errors.New("views: missing required dependency")

type Service struct {
	authz authz.Authorizer
	store Store
	newID func() uuid.UUID
}

func New(a authz.Authorizer, s Store, newID func() uuid.UUID) (*Service, error) {
	if a == nil || s == nil || newID == nil {
		return nil, ErrBadDeps
	}
	return &Service{authz: a, store: s, newID: newID}, nil
}

func versioned(v View, a reqctx.Actor) Version {
	return Version{Number: v.LastVersionNo, Name: v.Name, Filter: v.Filter, Display: v.Display, ChangedBy: a.UserID}
}

func validateCreate(in CreateInput) error {
	if !in.Entity.Valid() || (in.Scope != ScopePersonal && in.Scope != ScopeTeam && in.Scope != ScopeWorkspace) || len(in.Name) == 0 || len(in.Name) > 120 || (in.Scope == ScopeTeam && in.TeamID == uuid.Nil) {
		return apperr.Validation(apperr.FieldError{Path: "view", Code: "invalid", Message: "Invalid view input."})
	}
	return nil
}

func filterProblems(ps []filter.Problem) error {
	fs := make([]apperr.FieldError, 0, len(ps))
	for _, p := range ps {
		fs = append(fs, apperr.FieldError{Path: p.Path, Code: p.Code, Message: p.Message})
	}
	return apperr.Validation(fs...)
}

var _ API = (*Service)(nil)
var _ = ids.New
