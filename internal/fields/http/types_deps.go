package fieldshttp

import (
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// Deps are the collaborators of the handlers; every field is mandatory and NewDeps rejects a nil one.
type Deps struct {
	DB       db.DB
	Gate     authz.Authorizer
	Cache    Effective
	Resolver Resolver
	Matrix   Matrix
	Actors   Actors
	Types    Types
	Issues   Issues
	Opts     Options
}

// ErrBadDeps: a mandatory collaborator is nil.
var ErrBadDeps = errors.New("fieldshttp: missing dependency")

// NewDeps rejects a nil port: a handler without its authorizer, matrix or cache must not exist.
func NewDeps(d Deps) (Deps, error) {
	if d.DB == nil || d.Gate == nil || d.Cache == nil || d.Resolver == nil || d.Matrix == nil || d.Actors == nil || d.Types == nil || d.Issues == nil || d.Opts == nil {
		return Deps{}, ErrBadDeps
	}
	return d, nil
}

func pathID(r *router.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.Params["id"])
	if err != nil {
		return uuid.Nil, apperr.Validation(apperr.FieldError{Path: "id", Code: "invalid_uuid", Message: "Not a valid id."})
	}
	return id, nil
}

// mapErr renders the domain errors; anything else is returned as is.
func mapErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return apperr.NotFound("team")
	case errors.Is(err, ErrNotEnabled):
		return apperr.Validation(apperr.FieldError{Path: "type", Code: "not_enabled_in_team", Message: "The issue type is not enabled in this team."})
	}
	return err
}

// respond answers 200 with the body or 304 when If-None-Match names the etag of this caller's view.
func respond(r *router.Request, c *Config) *router.Response {
	h := http.Header{"Etag": {c.Header()}, "Cache-Control": {"private, max-age=0, must-revalidate"}, "Vary": {"Authorization, X-Draqen-Workspace, Accept-Language"}}
	if matches(r.Header.Get("If-None-Match"), c.Header()) {
		return &router.Response{Status: http.StatusNotModified, Headers: h}
	}
	return &router.Response{Status: http.StatusOK, Body: c, Headers: h}
}

func matches(inm, etag string) bool {
	for _, p := range strings.Split(inm, ",") {
		p = strings.TrimSpace(p)
		if p == "*" || strings.TrimPrefix(p, "W/") == strings.TrimPrefix(etag, "W/") {
			return true
		}
	}
	return false
}
