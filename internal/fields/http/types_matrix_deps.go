package fieldshttp

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// MatrixDeps are the collaborators of the matrix handlers; NewMatrixDeps rejects a nil one. Cursors may be nil: the versions list then answers 503.
type MatrixDeps struct {
	DB      db.DB
	Gate    authz.Authorizer
	Svc     *fieldcfg.MatrixService
	Cursors fieldcfg.Sealer
}

// NewMatrixDeps rejects a nil port.
func NewMatrixDeps(d MatrixDeps) (MatrixDeps, error) {
	if d.DB == nil || d.Gate == nil || d.Svc == nil {
		return MatrixDeps{}, ErrBadDeps
	}
	return d, nil
}

func uuidQuery(r *router.Request, name string) (*uuid.UUID, error) {
	v := r.Query.Get(name)
	if v == "" {
		return nil, nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		return nil, apperr.Validation(apperr.FieldError{Path: name, Code: "invalid_uuid", Message: "Not a valid id."})
	}
	return &id, nil
}

func okBody(body any) *router.Response { return &router.Response{Status: http.StatusOK, Body: body} }

// validationBody is FieldValidation of the contract.
func validationBody(rep fieldcfg.Report) map[string]any {
	res := make([]map[string]any, 0, len(rep.Resolutions))
	for _, x := range rep.Resolutions {
		res = append(res, map[string]any{"code": x.Code, "field": x.Field, "options": x.Options, "violating_issues": x.Count})
	}
	return map[string]any{"ok": rep.OK(), "errors": nonNil(rep.Errors), "warnings": nonNil(rep.Warnings), "resolutions": res}
}

func nonNil(in []fieldcfg.Issue) []fieldcfg.Issue {
	if in == nil {
		return []fieldcfg.Issue{}
	}
	return in
}
