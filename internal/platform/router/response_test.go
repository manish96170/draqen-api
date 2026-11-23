package router

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"testing"
)

func TestHelpers(t *testing.T) {
	if JSON(200, 1).Status != 200 || Created(1).Status != 201 || Accepted(1).Status != 202 || NoContent().Status != 204 {
		t.Fatal("status of response helpers")
	}
}

func TestWriteResponse(t *testing.T) {
	h := build(t, Deps{APIVersion: "v1"}, handlers(map[string]Handler{
		"listThings": func(context.Context, *Request) (*Response, error) { return NoContent(), nil },
		"getThing": func(context.Context, *Request) (*Response, error) {
			return &Response{Raw: []byte("raw"), ContentType: "text/plain"}, nil
		},
		"getMine": func(context.Context, *Request) (*Response, error) { return &Response{Body: make(chan int)}, nil },
	}))
	if w := do(h, "GET", "/v1/things", nil, ""); w.Code != 204 || w.Body.Len() != 0 || w.Header().Get("X-Draqen-Api-Version") != "v1" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("204: %d %q %v", w.Code, w.Body, w.Header())
	}
	if w := do(h, "GET", "/v1/things/x", nil, ""); w.Code != 200 || w.Body.String() != "raw" || w.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("raw: %d %q", w.Code, w.Body)
	}
	if w := do(h, "GET", "/v1/things/mine", nil, ""); w.Code != 500 || w.Header().Get("Content-Type") != problemType {
		t.Fatalf("unencodable body: %d", w.Code)
	}
	hs := build(t, Deps{Pin: "stream"}, map[string]Handler{"getStream": func(context.Context, *Request) (*Response, error) {
		return &Response{Status: 200, ContentType: "text/csv", Headers: http.Header{"X-Request-Id": {"forged"}},
			Stream: func(w io.Writer) error { _, err := io.WriteString(w, "a,b"); return err }}, nil
	}})
	w := do(hs, "GET", "/v1/stream", nil, "")
	if w.Body.String() != "a,b" || w.Header().Get("X-Request-Id") == "forged" || w.Header().Get("Content-Type") != "text/csv" {
		t.Fatalf("stream: %q %v", w.Body, w.Header())
	}
}

func TestParseResponseSchemas(t *testing.T) {
	got, err := ParseResponseSchemas("200:Issue|Other,201:inline,default:other.yaml#/components/schemas/X")
	want := []ResponseSchema{{"200", []string{"Issue", "Other"}}, {"201", []string{"inline"}}, {"default", []string{"other.yaml#/components/schemas/X"}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v %v", got, err)
	}
	if got, err := ParseResponseSchemas(""); got != nil || err != nil {
		t.Fatal("empty string is no responses")
	}
	for _, bad := range []string{"200", ":X", "200:", "200:A|", "200:A,,"} {
		if _, err := ParseResponseSchemas(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func BenchmarkServe(b *testing.B) {
	h := build(b, Deps{}, handlers(map[string]Handler{"getThing": func(context.Context, *Request) (*Response, error) { return NoContent(), nil }}))
	r := newRequest("GET", "/v1/things/0190a1b2-0000-7000-8000-000000000001", nil)
	w := &discard{h: http.Header{}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		h.ServeHTTP(w, r)
	}
}

type discard struct{ h http.Header }

func (d *discard) Header() http.Header         { return d.h }
func (d *discard) Write(b []byte) (int, error) { return len(b), nil }
func (d *discard) WriteHeader(int)             {}
