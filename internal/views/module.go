package views

import (
	"encoding/json"
	"errors"
	"reflect"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var ErrBadDeps = errors.New("views: missing required dependency")

const maxStoredFilterBytes = 50 * 1024

type Service struct {
	authz authz.Authorizer
	store Store
	newID func() uuid.UUID
	emit  Emitter
}

func New(a authz.Authorizer, s Store, newID func() uuid.UUID, emitters ...Emitter) (*Service, error) {
	if a == nil || s == nil || newID == nil || len(emitters) > 1 {
		return nil, ErrBadDeps
	}
	e := Emitter(noopEmitter{})
	if len(emitters) == 1 {
		if emitters[0] == nil {
			return nil, ErrBadDeps
		}
		e = emitters[0]
	}
	return &Service{authz: a, store: s, newID: newID, emit: e}, nil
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

func validateView(v View) error {
	return validateCreate(CreateInput{Entity: v.Entity, Scope: v.Scope, TeamID: v.TeamID, Name: v.Name})
}

func storedFilterOK(ast filter.AST) error {
	b, err := json.Marshal(ast)
	if err != nil || len(b) > maxStoredFilterBytes {
		return apperr.Validation(apperr.FieldError{Path: "filter", Code: "view.filter_too_large", Message: "The saved filter is too large."})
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

func systemImmutable() error { return apperr.New(apperr.CodeForbidden, "views.error.system_immutable") }

// sameActor binds the explicit service actor to the trusted request actor. WithActor is public for test and internal composition;
// therefore the platform request/job boundary remains responsible for minting system actors, rather than this caller input.
func sameActor(a, b reqctx.Actor) bool { return reflect.DeepEqual(a, b) }

var _ API = (*Service)(nil)
var _ = ids.New
