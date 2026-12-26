package filter

//authz:public validateFilter needs authentication only; the atoms that prune fields are read in handler_viewer.go

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// ValidateRequest is the body of POST /v1/filters/validate.
type ValidateRequest struct {
	EntityType Entity `json:"entity_type"`
	Filter     AST    `json:"filter"`
}

// ValidateFilter is POST /v1/filters/validate (validateFilter): Validate for the viewer. It needs no atom beyond authentication, reports
// every problem at once as a 200 with valid=false, and returns the normal form when valid. A custom field the viewer cannot see is an
// unknown field, so the answer does not reveal that it exists.
func ValidateFilter(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		var in ValidateRequest
		if err := r.Bind(&in); err != nil {
			return nil, err
		}
		if !in.EntityType.Valid() {
			return nil, apperr.Validation(apperr.FieldError{Path: "entity_type", Code: CodeBadValue, Message: "Unknown entity type."})
		}
		if in.Filter == nil {
			return nil, apperr.Validation(apperr.FieldError{Path: "filter", Code: CodeInvalid, Message: "A filter document is required."})
		}
		vc, _, err := d.viewer(ctx, r, in.EntityType)
		if err != nil {
			return nil, err
		}
		n, probs := Validate(vc, in.EntityType, in.Filter)
		out := ValidateResponse{Valid: len(probs) == 0, Problems: []Diag{}}
		if out.Valid {
			out.Filter, out.LocalCompleteHint = n.AST, localComplete(in.EntityType, vc, n.AST)
		} else {
			out.Problems = problemDiags(probs)
		}
		return &router.Response{Status: http.StatusOK, Body: out}, nil
	}
}
