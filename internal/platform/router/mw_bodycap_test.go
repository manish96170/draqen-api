package router

import (
	"context"
	"io"
	"strings"
	"testing"
)

func TestBodyCap(t *testing.T) {
	var read int
	h := build(t, Deps{}, handlers(map[string]Handler{"createThing": func(_ context.Context, r *Request) (*Response, error) {
		b, err := io.ReadAll(r.Body)
		read = len(b)
		return NoContent(), err
	}}))
	if w := do(h, "POST", "/v1/things", nil, strings.Repeat("x", 64)); w.Code != 204 || read != 64 {
		t.Fatalf("at the limit: %d read %d", w.Code, read)
	}
	w := do(h, "POST", "/v1/things", nil, strings.Repeat("x", 65))
	if w.Code != 413 || !strings.Contains(w.Body.String(), `"code":"validation_failed"`) {
		t.Fatalf("over: %d %s", w.Code, w.Body)
	}
}

func TestBodyCapUnknownLengthAndDefault(t *testing.T) {
	h := build(t, Deps{}, handlers(map[string]Handler{"createThing": func(_ context.Context, r *Request) (*Response, error) {
		_, err := io.ReadAll(r.Body)
		return nil, err
	}}))
	r := newRequest("POST", "/v1/things", io.NopCloser(strings.NewReader(strings.Repeat("x", 65))))
	r.ContentLength = -1
	if w := serve(h, r); w.Code != 413 {
		t.Fatalf("chunked over limit: %d", w.Code)
	}
	if bodyLimit(&Route{}) != 1<<20 || bodyLimit(nil) != 1<<20 {
		t.Fatal("default limit is not 1 MiB")
	}
}

func TestGetFilterCap(t *testing.T) {
	h := build(t, Deps{}, handlers(nil))
	if w := do(h, "GET", "/v1/things?filter="+strings.Repeat("a", 8192), nil, ""); w.Code != 200 {
		t.Fatalf("8 KB filter: %d", w.Code)
	}
	w := do(h, "GET", "/v1/things?filter="+strings.Repeat("a", 8193), nil, "")
	if w.Code != 400 || !strings.Contains(w.Body.String(), `"path":"filter"`) {
		t.Fatalf("over 8 KB: %d %s", w.Code, w.Body)
	}
}
