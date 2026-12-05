package adapters

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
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

// DefaultMaxBody caps the buffered response body. The payload of a synchronous Lambda response is limited to 6 MiB and a binary body grows by
// a third when it is base64 encoded, so 4 MiB of body always fits.
const DefaultMaxBody = 4 << 20

// ErrResponseTooLarge is returned by Write once the body passed the cap; the invocation then answers a 502 problem.
var ErrResponseTooLarge = errors.New("adapters: response body exceeds the synchronous Lambda limit")

type recorder struct {
	h      http.Header
	status int
	buf    bytes.Buffer
	max    int
	over   bool
}

func (r *recorder) Header() http.Header { return r.h }

func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
}

func (r *recorder) Write(b []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	if r.over || r.buf.Len()+len(b) > r.max {
		r.over = true
		return 0, ErrResponseTooLarge
	}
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
// goroutine outlives the invocation). MaxBody caps the buffered body (default DefaultMaxBody): a larger one is a 502 problem, never an
// oversized or unbounded buffer.
type APIGWOptions struct {
	Flush   func(ctx context.Context)
	MaxBody int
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
		rec := &recorder{h: http.Header{}, max: o.maxBody()}
		defer func() {
			if recover() != nil {
				resp = problem(http.StatusInternalServerError)
			}
		}()
		h.ServeHTTP(rec, req)
		if rec.over {
			return problem(http.StatusBadGateway), nil
		}
		return rec.response(), nil
	}
}

func problem(status int) APIGWResponse {
	return APIGWResponse{StatusCode: status, Headers: map[string]string{"content-type": "application/problem+json"},
		Body: fmt.Sprintf(`{"type":"about:blank","title":%q,"status":%d}`, http.StatusText(status), status)}
}

func (o APIGWOptions) maxBody() int {
	if o.MaxBody > 0 {
		return o.MaxBody
	}
	return DefaultMaxBody
}
