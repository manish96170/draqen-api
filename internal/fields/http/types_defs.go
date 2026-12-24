package fieldshttp

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/fields"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// DefDeps are the collaborators of the definition handlers; NewDefDeps rejects a nil one.
type DefDeps struct {
	DB   db.DB
	Gate authz.Authorizer
	Svc  *fields.Service
}

// NewDefDeps rejects a nil port.
func NewDefDeps(d DefDeps) (DefDeps, error) {
	if d.DB == nil || d.Gate == nil || d.Svc == nil {
		return DefDeps{}, ErrBadDeps
	}
	return d, nil
}

func ok(body any) *router.Response { return &router.Response{Status: http.StatusOK, Body: body} }

func (d DefDeps) write(r *router.Request, fn func(ctxTx db.Tx) (fields.Def, error)) (*router.Response, error) {
	var out fields.Def
	err := d.DB.WithTx(r.Context(), db.TxOptions{}, func(_ context.Context, tx db.Tx) error {
		var err error
		out, err = fn(tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return ok(out), nil
}

func requiredField(path string) error {
	return apperr.Validation(apperr.FieldError{Path: path, Code: "required", Message: "Required."})
}
