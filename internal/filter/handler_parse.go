package filter

//authz:public parseQuery needs authentication only; the atoms that prune fields are read in handler_viewer.go

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// ParseRequest is the body of POST /v1/filters/parse: exactly one of Text and AST. ResolveValues is accepted for the contract and has no
// effect: no value is resolved against stored data.
type ParseRequest struct {
	EntityType    Entity  `json:"entity_type"`
	Text          *string `json:"text"`
	AST           AST     `json:"ast"`
	ResolveValues *bool   `json:"resolve_values"`
}

// ParseQuery is POST /v1/filters/parse (parseQuery): query text to a filter document, or a document to its canonical text. It needs no
// atom beyond authentication; fields are judged with the viewer's own registry. It reads nothing but the viewer's atoms and never runs the
// query. Syntax errors are a 200 with diagnostics; a malformed body or a text above 8192 bytes is a 400.
func ParseQuery(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		var in ParseRequest
		if err := r.Bind(&in); err != nil {
			return nil, err
		}
		if !in.EntityType.Valid() {
			return nil, apperr.Validation(apperr.FieldError{Path: "entity_type", Code: CodeBadValue, Message: "Unknown entity type."})
		}
		if (in.Text == nil) == (in.AST == nil) {
			return nil, apperr.Validation(apperr.FieldError{Path: "text", Code: CodeInvalid, Message: "Send exactly one of text and ast."})
		}
		if in.Text != nil && len(*in.Text) > MaxQueryLength {
			return nil, apperr.Validation(apperr.FieldError{Path: "text", Code: CodeTooLong, Message: "The query is longer than 8192 bytes."})
		}
		vc, _, err := d.viewer(ctx, r, in.EntityType)
		if err != nil {
			return nil, err
		}
		return &router.Response{Status: http.StatusOK, Body: parseBody(in, vc)}, nil
	}
}

func parseBody(in ParseRequest, vc Ctx) ParseResponse {
	out := ParseResponse{RegistryVersion: Version(in.EntityType), Diagnostics: []Diag{}}
	var ds []Diag
	if in.Text != nil {
		res := Parse(in.EntityType, *in.Text, ParseOpts{Viewer: &vc})
		out.AST, ds, out.Warnings = res.AST, res.Diagnostics, res.Warnings
	} else {
		out.AST = in.AST
	}
	if len(ds) == 0 {
		n, probs := Validate(vc, in.EntityType, out.AST)
		if len(probs) > 0 {
			ds, out.AST = problemDiags(probs), nil
		} else {
			out.AST, out.FilterHash = n.AST, n.Hash
			if txt, err := Print(in.EntityType, n.AST, PrintOpts{Custom: vc.Custom}); err == nil {
				out.Text = txt
			}
		}
	}
	if ds != nil {
		out.Diagnostics = ds
	}
	return out
}
