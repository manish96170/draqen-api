package workflowhttp

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

// Deps are the collaborators of the handlers. Every field is mandatory; the constructors panic-free check them in New.
type Deps struct {
	DB         db.DB
	Gate       authz.Authorizer
	TeamTypes  *teamtypes.Service
	Visibility *teamtypes.Visibility
	Lifecycle  Lifecycle
	Mapper     Mapper
	Drafts     DraftPatcher
	Publisher  Publisher
	Ent        Entitlements
}

const paramID = "id"

func pathID(r *router.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.Params[paramID])
	if err != nil {
		return uuid.Nil, apperr.Validation(apperr.FieldError{Path: paramID, Code: "invalid_uuid", Message: "Not a valid id."})
	}
	return id, nil
}

func queryTeam(r *router.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.Query.Get("team_id"))
	if err != nil {
		return uuid.Nil, apperr.Validation(apperr.FieldError{Path: "team_id", Code: "invalid_uuid", Message: "A valid team_id is required."})
	}
	return id, nil
}

func requiredField(path string) error {
	return apperr.Validation(apperr.FieldError{Path: path, Code: "required", Message: "Required."})
}

func invalidParam(path, msg string) error {
	return apperr.Validation(apperr.FieldError{Path: path, Code: "invalid", Message: msg})
}
