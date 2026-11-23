package router

import (
	"bytes"
	"context"
	"errors"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestReviewStaticMethodPrecedence(t *testing.T) {
	tb, _ := NewTable(testRoutes)
	rt, _, allow, _ := tb.Lookup("PATCH", "/v1/things/mine")
	if rt != nil {
		t.Errorf("static GET path matched param PATCH: %s; want 405 allow GET, got %v", rt.OperationID, allow)
	}
}

func TestReviewCORSBodyCapAndPanic(t *testing.T) {
	d := Deps{Origins: allowList(map[string]string{"https://app.example.test": ""})}
	h := build(t, d, handlers(map[string]Handler{"getMine": func(context.Context, *Request) (*Response, error) { panic("bad") }}))
	for _, tc := range []struct{ method, path, body string }{{"POST", "/v1/things", strings.Repeat("x", 65)}, {"GET", "/v1/things/mine", ""}} {
		w := do(h, tc.method, tc.path, map[string]string{"Origin": "https://app.example.test"}, tc.body)
		if w.Header().Get("Access-Control-Allow-Origin") == "" || w.Header().Get("Vary") == "" {
			t.Errorf("%s %s status %d: headers %v", tc.method, tc.path, w.Code, w.Header())
		}
	}
}

func TestReviewCORSSanitizesHandlerHeaders(t *testing.T) {
	d := Deps{Origins: allowList(map[string]string{"https://app.example.test": ""})}
	h := build(t, d, handlers(map[string]Handler{"listThings": func(context.Context, *Request) (*Response, error) {
		return &Response{Status: 200, Headers: http.Header{"Access-Control-Allow-Credentials": {"true"}, "Access-Control-Allow-Origin": {"*"}}}, nil
	}}))
	w := do(h, "GET", "/v1/things", map[string]string{"Origin": "https://evil.example.test"}, "")
	if w.Header().Get("Access-Control-Allow-Credentials") != "" || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("denied origin received permissive CORS headers: %v", w.Header())
	}
}

func TestReviewExposeRateLimitHeaders(t *testing.T) {
	d := Deps{Origins: allowList(map[string]string{"https://app.example.test": ""})}
	w := do(build(t, d, handlers(nil)), "GET", "/v1/things", map[string]string{"Origin": "https://app.example.test"}, "")
	if !strings.Contains(w.Header().Get("Access-Control-Expose-Headers"), "X-RateLimit-Requests-Limit") {
		t.Errorf("missing actual rate-limit header in %s", w.Header().Get("Access-Control-Expose-Headers"))
	}
}

func TestReviewNotFoundUniform(t *testing.T) {
	a := apperr.NotFound("issue")
	b := apperr.NotFound("issue")
	a.Message = "hidden issue"
	b.Message = "absent issue"
	h := build(t, Deps{}, handlers(map[string]Handler{"getThing": func(_ context.Context, r *Request) (*Response, error) {
		if r.Params["id"] == "hidden" {
			return nil, a
		}
		return nil, b
	}}))
	hdr := map[string]string{"X-Request-Id": "same"}
	x, y := do(h, "GET", "/v1/things/hidden", hdr, ""), do(h, "GET", "/v1/things/absent", hdr, "")
	if x.Body.String() != y.Body.String() {
		t.Errorf("hidden=%s absent=%s", x.Body.String(), y.Body.String())
	}
}

func TestReviewGenericConflictRetry(t *testing.T) {
	e := apperr.Conflict(nil)
	e.Retry = time.Second
	w := do(build(t, Deps{}, handlers(map[string]Handler{"listThings": failWith(e)})), "GET", "/v1/things", nil, "")
	if strings.Contains(w.Body.String(), "extensions") {
		t.Errorf("generic conflict has extensions: %s", w.Body.String())
	}
}

func TestReviewUnknownCode(t *testing.T) {
	e := apperr.New("tenant_busy", "")
	e.Status = 429
	e.Message = "Tenant busy."
	w := do(build(t, Deps{}, handlers(map[string]Handler{"listThings": failWith(e)})), "GET", "/v1/things", nil, "")
	if w.Code != 429 {
		t.Errorf("feature-specific 429 became %d: %s", w.Code, w.Body.String())
	}
}

func TestReviewChunkedCapIgnoredRead(t *testing.T) {
	h := build(t, Deps{}, handlers(nil))
	r := newRequest("POST", "/v1/things", io.NopCloser(strings.NewReader(strings.Repeat("x", 65))))
	r.ContentLength = -1
	w := serve(h, r)
	if w.Code != 413 {
		t.Errorf("unknown-length oversized request returned %d", w.Code)
	}
}

func TestReviewCursorOutputSize(t *testing.T) {
	c := Cursor{ID: "1", Order: "created_at", Dir: "asc", Sort: strings.Repeat("a", 500)}
	tok, err := EncodeCursor(c, "")
	if err != nil {
		return
	} // spec bounds the token at 512 (F00 After maxLength); an unrepresentable cursor must fail at encode, not later at decode
	if _, err = DecodeCursor(tok, "", "created_at", "asc"); err != nil {
		t.Errorf("encoded length %d is rejected on roundtrip: %v", len(tok), err)
	}
}

func TestReviewErrorLogSecrets(t *testing.T) {
	var logs bytes.Buffer
	d := Deps{Logger: slog.New(slog.NewTextHandler(&logs, nil))}
	h := build(t, d, handlers(map[string]Handler{"listThings": failWith(errors.New("secret-test-value"))}))
	do(h, "GET", "/v1/things", nil, "")
	if strings.Contains(logs.String(), "secret-test-value") {
		t.Errorf("error cause logged: %s", logs.String())
	}
}
