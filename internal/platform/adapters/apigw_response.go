package adapters

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"mime"
	"net/http"
	"strings"
)

// APIGWResponse is the payload format 2.0 response. Set-Cookie values travel in Cookies, other multi-value headers are joined by comma.
type APIGWResponse struct {
	StatusCode int               `json:"statusCode"`
	Headers    map[string]string `json:"headers,omitempty"`
	Cookies    []string          `json:"cookies,omitempty"`
	Body       string            `json:"body"`
	IsBase64   bool              `json:"isBase64Encoded"`
}

type recorder struct {
	h      http.Header
	status int
	buf    bytes.Buffer
}

func (r *recorder) Header() http.Header { return r.h }

func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
}

func (r *recorder) Write(b []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	return r.buf.Write(b)
}

func textual(h http.Header) bool {
	if h.Get("Content-Encoding") != "" {
		return false
	}
	mt, _, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil {
		return false
	}
	return strings.HasPrefix(mt, "text/") || mt == "application/json" || mt == "application/problem+json" ||
		mt == "application/xml" || mt == "application/x-www-form-urlencoded" || strings.HasSuffix(mt, "+json") || strings.HasSuffix(mt, "+xml")
}

func (r *recorder) response() APIGWResponse {
	out := APIGWResponse{StatusCode: max(r.status, http.StatusOK), Headers: map[string]string{}}
	for k, v := range r.h {
		if strings.EqualFold(k, "Set-Cookie") {
			out.Cookies = append(out.Cookies, v...)
			continue
		}
		out.Headers[strings.ToLower(k)] = strings.Join(v, ",")
	}
	if textual(r.h) {
		out.Body = r.buf.String()
	} else if r.buf.Len() > 0 {
		out.Body, out.IsBase64 = base64.StdEncoding.EncodeToString(r.buf.Bytes()), true
	}
	return out
}

// APIGWOptions: Flush runs after the response is complete and before the handler returns (RULE-31: usage and rate-limit flush, no
// goroutine outlives the invocation).
type APIGWOptions struct {
	Flush func(ctx context.Context)
}

// APIGWHandler serves each event through h. An unconvertible event is a 400 problem, a panic a 500; neither is an invocation error, so
// Lambda does not retry them. The error return stays for the runtime signature.
func APIGWHandler(h http.Handler, o APIGWOptions) func(context.Context, APIGWRequest) (APIGWResponse, error) {
	return func(ctx context.Context, ev APIGWRequest) (resp APIGWResponse, _ error) {
		if o.Flush != nil {
			defer o.Flush(ctx)
		}
		req, err := ev.ToHTTP(ctx)
		if err != nil {
			return problem(http.StatusBadRequest), nil
		}
		rec := &recorder{h: http.Header{}}
		defer func() {
			if recover() != nil {
				resp = problem(http.StatusInternalServerError)
			}
		}()
		h.ServeHTTP(rec, req)
		return rec.response(), nil
	}
}

func problem(status int) APIGWResponse {
	return APIGWResponse{StatusCode: status, Headers: map[string]string{"content-type": "application/problem+json"},
		Body: fmt.Sprintf(`{"type":"about:blank","title":%q,"status":%d}`, http.StatusText(status), status)}
}
