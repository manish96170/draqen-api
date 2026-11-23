package router

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/ids"
)

const problemType = "application/problem+json"

var known = func() map[apperr.Code]bool {
	m := map[apperr.Code]bool{}
	for _, c := range apperr.AllCodes() {
		m[c] = true
	}
	return m
}()

// normalise enforces the closed error list and the uniformity rules: an unknown code or a status outside 4xx and 5xx becomes the generic
// internal error; not_found never carries fields or extensions; a conflict without extensions.current carries neither (D-07).
func normalise(err error) *apperr.Error {
	var ae *apperr.Error
	var mb *http.MaxBytesError
	switch {
	case errors.As(err, &mb):
		return bodyTooLarge()
	case errors.As(err, &ae):
	case err != nil:
		ae = apperr.Wrap(err)
	}
	if ae == nil || !known[ae.Code] || ae.Status != 0 && (ae.Status < 400 || ae.Status > 599) {
		return apperr.New(apperr.CodeInternal, "")
	}
	switch _, cur := ae.Extensions["current"]; {
	case ae.Code == apperr.CodeNotFound, ae.Code == apperr.CodeConflict && !cur:
		c := *ae
		c.Fields, c.Extensions = nil, nil
		return &c
	}
	return ae
}

func ensureID(r *Request) string {
	if r.Meta.RequestID == "" {
		r.Meta.RequestID = ids.New().String()
	}
	return r.Meta.RequestID
}

// problemResponse renders err with the instance Policy (the only place entitlement_required may change status) as problem+json.
func problemResponse(d Deps, r *Request, err error) *Response {
	ae := normalise(err)
	status, body := d.Problem.Render(ae, ensureID(r), r.Actor.Language)
	resp := &Response{Status: status, Raw: body, ContentType: problemType}
	if ae.Retry > 0 && status != 500 {
		resp.Headers = http.Header{"Retry-After": {strconv.Itoa(int(math.Ceil(ae.Retry.Seconds())))}}
	}
	return resp
}

// settle turns a leftover error or nil response into a problem response so outer middleware can still decorate it.
func settle(d Deps, r *Request, resp *Response, err error) *Response {
	if err != nil || resp == nil {
		return problemResponse(d, r, err)
	}
	return resp
}

func bodyTooLarge() *apperr.Error {
	e := apperr.Validation(apperr.FieldError{Code: "body_too_large", Message: "The request body is too large."})
	e.Status, e.MessageKey, e.Message = http.StatusRequestEntityTooLarge, "error.body_too_large", "The request body is too large."
	return e
}

// problemMW (14) is the innermost wrapper: it renders the handler's error so every outer middleware (rate-limit headers, idempotency
// release) sees an ordinary response. 5xx causes are logged here, never rendered.
func problemMW(d Deps) Middleware {
	return func(next Handler) Handler {
		return func(ctx context.Context, r *Request) (*Response, error) {
			resp, err := next(ctx, r)
			if err == nil && resp != nil {
				return resp, nil
			}
			resp = problemResponse(d, r, err)
			if resp.Status >= 500 {
				d.log().ErrorContext(ctx, "router: request failed", "request_id", r.Meta.RequestID, "status", resp.Status, "error", err)
			}
			return resp, nil
		}
	}
}

func edge(d Deps) []Middleware {
	return []Middleware{recoverMW(d), requestIDMW(d), obsMW(d), bodyCapMW(d), corsMW(d)}
}

// Chain returns the fixed order of doc.go. U08 owns positions 1 to 5 and 14; U09, U17 and U19 insert theirs between cors and problem.
func Chain(cfg Deps) []Middleware { return append(edge(cfg), problemMW(cfg)) }
