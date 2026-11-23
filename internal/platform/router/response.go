package router

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func JSON(status int, v any) *Response { return &Response{Status: status, Body: v} }

func Created(v any) *Response { return JSON(http.StatusCreated, v) }

func Accepted(v any) *Response { return JSON(http.StatusAccepted, v) }

func NoContent() *Response { return &Response{Status: http.StatusNoContent} }

func (r *Response) header(k, v string) {
	if r.Headers == nil {
		r.Headers = http.Header{}
	}
	r.Headers.Set(k, v)
}

func (r *Response) encode() ([]byte, string, error) {
	switch {
	case r.Raw != nil:
		return r.Raw, r.ContentType, nil
	case r.Body == nil:
		return nil, "", nil
	}
	b, err := json.Marshal(r.Body)
	if err != nil {
		return nil, "", fmt.Errorf("router: encode response: %w", err)
	}
	return b, "application/json", nil
}

func (d Deps) log() *slog.Logger {
	if d.Logger != nil {
		return d.Logger
	}
	return slog.Default()
}

// writeResponse is the one place bytes leave the router: X-Request-Id and the fixed security headers are set last so a handler cannot
// override them.
func writeResponse(w http.ResponseWriter, d Deps, r *Request, resp *Response) {
	h := w.Header()
	for k, v := range resp.Headers {
		h[k] = v
	}
	h.Set("X-Request-Id", ensureID(r))
	h.Set("X-Content-Type-Options", "nosniff")
	if d.APIVersion != "" {
		h.Set("X-Draqen-Api-Version", d.APIVersion)
	}
	status := resp.Status
	if status == 0 {
		status = http.StatusOK
	}
	if resp.Stream != nil {
		defer func() {
			if p := recover(); p != nil {
				d.log().Error("router: panic in stream", "request_id", r.Meta.RequestID, "panic_type", fmt.Sprintf("%T", p))
			}
		}()
		if resp.ContentType != "" {
			h.Set("Content-Type", resp.ContentType)
		}
		w.WriteHeader(status)
		if err := resp.Stream(w); err != nil {
			d.log().Error("router: stream failed", "request_id", r.Meta.RequestID)
		}
		return
	}
	b, ct, err := resp.encode()
	if err != nil {
		d.log().Error("router: response encoding failed", "request_id", r.Meta.RequestID)
		pr := problemResponse(d, r, apperr.New(apperr.CodeInternal, ""))
		b, ct, status = pr.Raw, pr.ContentType, pr.Status
	}
	if status == http.StatusNoContent || status == http.StatusNotModified {
		b = nil
	}
	if ct != "" && b != nil {
		h.Set("Content-Type", ct)
	}
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

// ResponseSchema is one entry of Route.ResponseSchemas: Status is the OpenAPI key ("200", "default", "2XX"), Schemas the sorted media
// schemas ("inline" for an inline one, an external ref verbatim).
type ResponseSchema struct {
	Status  string
	Schemas []string
}

// ParseResponseSchemas reads the frozen string format `status:Schema[|Schema]` joined by commas; an empty string is no responses.
func ParseResponseSchemas(s string) ([]ResponseSchema, error) {
	if s == "" {
		return nil, nil
	}
	var out []ResponseSchema
	for _, e := range strings.Split(s, ",") {
		status, names, ok := strings.Cut(e, ":")
		if !ok || status == "" || names == "" {
			return nil, fmt.Errorf("router: bad response schema entry %q", e)
		}
		list := strings.Split(names, "|")
		for _, n := range list {
			if n == "" {
				return nil, fmt.Errorf("router: empty schema name in %q", e)
			}
		}
		out = append(out, ResponseSchema{Status: status, Schemas: list})
	}
	return out, nil
}
