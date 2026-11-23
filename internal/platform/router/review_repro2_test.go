package router

import (
	"context"
	"io"
	"testing"
)

func TestReviewBindInvalidUTF8(t *testing.T) {
	h := build(t, Deps{}, handlers(map[string]Handler{"createThing": func(_ context.Context, r *Request) (*Response, error) {
		var v struct {
			Name string `json:"name"`
		}
		if e := r.Bind(&v); e != nil {
			return nil, e
		}
		return NoContent(), nil
	}}))
	w := do(h, "POST", "/v1/things", map[string]string{"Content-Type": "application/json"}, "{\"name\":\"\xff\"}")
	if w.Code == 204 {
		t.Errorf("invalid UTF-8 accepted: %d", w.Code)
	}
}

func TestReviewBindContentType(t *testing.T) {
	h := build(t, Deps{}, handlers(map[string]Handler{"createThing": func(_ context.Context, r *Request) (*Response, error) {
		var v struct {
			Name string `json:"name"`
		}
		if e := r.Bind(&v); e != nil {
			return nil, e
		}
		return NoContent(), nil
	}}))
	w := do(h, "POST", "/v1/things", map[string]string{"Content-Type": "text/plain"}, "{\"name\":\"value\"}")
	if w.Code == 204 {
		t.Errorf("text/plain JSON accepted: %d", w.Code)
	}
}

func TestReviewMutableRoute(t *testing.T) {
	routes := []Route{{Method: "GET", Pattern: "/v1/x", OperationID: "x", Auth: "public", Permissions: []string{"allowed"}, Cost: CostSpec{Includes: map[string]int{"child": 1}}}}
	tb, _ := NewTable(routes)
	routes[0].Permissions[0] = "altered"
	routes[0].Cost.Includes["child"] = 99
	rt, _, _, _ := tb.Lookup("GET", "/v1/x")
	if rt.Permissions[0] != "allowed" || rt.Cost.Includes["child"] != 1 {
		t.Errorf("route aliases input: %+v", rt)
	}
	rt.OperationID = "changed"
	rt2, _, _, _ := tb.Lookup("GET", "/v1/x")
	if rt2.OperationID != "x" {
		t.Errorf("lookup aliases immutable table: %s", rt2.OperationID)
	}
}

func TestReviewStreamingPin(t *testing.T) {
	h := build(t, Deps{}, handlers(map[string]Handler{"listThings": func(context.Context, *Request) (*Response, error) {
		return &Response{Status: 200, Stream: func(w io.Writer) error { _, e := io.WriteString(w, "stream"); return e }}, nil
	}}))
	w := do(h, "GET", "/v1/things", nil, "")
	if w.Body.String() == "stream" {
		t.Errorf("unpinned API route streamed successfully: %d", w.Code)
	}
}
