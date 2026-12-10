package issueviews

import (
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

const (
	atomViewRead    = "view.read"
	atomPrefsEdit   = "me.prefs.edit"
	paramID         = "id"
	entityView      = "view"
	statusNoContent = 204
)

// Deps are the collaborators of the display override handlers.
type Deps struct {
	DB    db.DB
	Gate  authz.Authorizer
	Store DisplayStore
}

// keyOf builds the own-row key from the authenticated actor and the {id} path parameter. The user is always the actor's: a request
// cannot name another user's row.
func keyOf(r *router.Request) (Key, error) {
	id, err := uuid.Parse(r.Params[paramID])
	if err != nil {
		return Key{}, apperr.Validation(apperr.FieldError{Path: paramID, Code: "invalid_uuid", Message: "Not a valid id."})
	}
	return Key{Workspace: r.Actor.WorkspaceID, User: r.Actor.UserID, View: id}, nil
}

// mapErr turns the store errors into the problems of the contract: 404 and 409 with the current state.
func mapErr(err error) error {
	var ce *ConflictError
	switch {
	case errors.Is(err, ErrViewNotFound):
		return apperr.NotFound(entityView)
	case errors.As(err, &ce):
		return apperr.Conflict(ce.Current)
	}
	return err
}
