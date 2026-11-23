package router

import (
	"context"
	"net/http"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

func TestReviewUnencodableSeenAs500ByOuterMiddleware(t *testing.T) {
	var seen int
	d := Deps{Level: obs.Standard, Trace: func(ctx context.Context, _ string) (context.Context, func(int)) {
		return ctx, func(s int) { seen = s }
	}}
	h := build(t, d, handlers(map[string]Handler{"listThings": func(context.Context, *Request) (*Response, error) {
		return &Response{Status: 200, Body: make(chan int)}, nil
	}}))
	if w := do(h, "GET", "/v1/things", nil, ""); w.Code != 500 || seen != 500 {
		t.Errorf("final %d, observed %d", w.Code, seen)
	}
}

func TestFeatureCodeRules(t *testing.T) {
	for _, tc := range []struct {
		code   apperr.Code
		status int
		want   int
	}{{"tenant_busy", 429, 429}, {"tenant_busy", 503, 503}, {"tenant_busy", 0, 500}, {"tenant_busy", 500, 500}, {"Bad Code!", 429, 500}, {"tenant_busy", 302, 500}} {
		e := apperr.New(tc.code, "")
		e.Status = tc.status
		w := do(build(t, Deps{}, handlers(map[string]Handler{"listThings": failWith(e)})), "GET", "/v1/things", nil, "")
		if w.Code != tc.want {
			t.Errorf("%q/%d: got %d want %d", tc.code, tc.status, w.Code, tc.want)
		}
	}
}

func TestBindContentTypeParams(t *testing.T) {
	r := newReq(`{"name":"a"}`)
	var b body
	if err := r.Bind(&b); err != nil {
		t.Fatal(err)
	}
	r = newReq(`{"name":"a"}`)
	r.Header.Del("Content-Type")
	if err := r.Bind(&b); err == nil || err.(*apperr.Error).Status != http.StatusUnsupportedMediaType {
		t.Fatalf("missing content type: %v", err)
	}
}
