package router

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

const maxJSONDepth = 64

func invalid(path, code, msg string) *apperr.Error {
	return apperr.Validation(apperr.FieldError{Path: path, Code: code, Message: msg})
}

// body reads the (size-capped) body once and leaves a replayable copy in r.Body, so Bind, ExpectedVersion and the idempotency hash can
// all read it.
func (r *Request) body() ([]byte, error) {
	if r.Request == nil || r.Body == nil {
		return nil, nil
	}
	limit := bodyLimit(r.Route)
	b, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	var mb *http.MaxBytesError
	switch {
	case errors.As(err, &mb), int64(len(b)) > limit:
		return nil, bodyTooLarge()
	case err != nil:
		return nil, invalid("", "invalid_body", "The request body could not be read.")
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	return b, nil
}

// tooDeep scans for nesting beyond maxJSONDepth outside strings (JSON depth bomb).
func tooDeep(b []byte) bool {
	depth, inStr, esc := 0, false, false
	for _, c := range b {
		switch {
		case inStr && esc:
			esc = false
		case inStr && c == '\\':
			esc = true
		case c == '"':
			inStr = !inStr
		case inStr:
		case c == '{' || c == '[':
			if depth++; depth > maxJSONDepth {
				return true
			}
		case c == '}' || c == ']':
			depth--
		}
	}
	return false
}

// Bind decodes the JSON body strictly (media type other than application/json is 415 validation_failed, invalid UTF-8, unknown fields, trailing data and nesting beyond 64 are validation_failed; above the route body
// limit it is a 413 validation_failed).
func (r *Request) Bind(v any) error {
	b, err := r.body()
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return invalid("", "body_required", "A JSON body is required.")
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		e := invalid("", "unsupported_media_type", "The body must be application/json.")
		e.Status = http.StatusUnsupportedMediaType
		return e
	}
	if !utf8.Valid(b) {
		return invalid("", "invalid_utf8", "The body is not valid UTF-8.")
	}
	if tooDeep(b) {
		return invalid("", "too_deep", "The JSON document is nested too deeply.")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return bindError(err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return invalid("", "trailing_data", "The body holds more than one JSON value.")
	}
	return nil
}

func bindError(err error) error {
	var ut *json.UnmarshalTypeError
	if errors.As(err, &ut) {
		return invalid(ut.Field, "invalid_type", "The value has the wrong type.")
	}
	if name, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return invalid(strings.Trim(name, `"`), "unknown_field", "The field is not known.")
	}
	return invalid("", "invalid_json", "The body is not valid JSON.")
}

// ExpectedVersion reads the body field expected_version: nil when the body or the field is absent, validation_failed when it is not a
// non-negative integer (null included).
func (r *Request) ExpectedVersion() (*int, error) {
	b, err := r.body()
	if err != nil || len(bytes.TrimSpace(b)) == 0 {
		return nil, err
	}
	var doc map[string]json.RawMessage
	if json.Unmarshal(b, &doc) != nil {
		return nil, invalid("", "invalid_json", "The body is not valid JSON.")
	}
	raw, ok := doc["expected_version"]
	if !ok {
		return nil, nil
	}
	var n int
	d := json.NewDecoder(bytes.NewReader(raw))
	if err := d.Decode(&n); err != nil || n < 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, invalid("expected_version", "invalid_version", "expected_version must be a non-negative integer.")
	}
	return &n, nil
}
