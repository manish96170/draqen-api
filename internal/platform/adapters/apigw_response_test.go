package adapters

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
)

func serve(h http.HandlerFunc, flushed *bool) func(context.Context, APIGWRequest) (APIGWResponse, error) {
	return APIGWHandler(h, APIGWOptions{Flush: func(context.Context) { *flushed = true }})
}

func TestResponseGolden(t *testing.T) {
	var flushed bool
	ev := load(t, "function_url")
	text, _ := serve(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Add("Set-Cookie", "a=1")
		w.Header().Add("Set-Cookie", "b=2")
		w.Header().Add("Vary", "Origin")
		w.Header().Add("Vary", "Accept")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}, &flushed)(context.Background(), ev)
	want := APIGWResponse{StatusCode: 201, Headers: map[string]string{"content-type": "application/json", "vary": "Origin,Accept"},
		Cookies: []string{"a=1", "b=2"}, Body: `{"ok":true}`}
	if !reflect.DeepEqual(text, want) || !flushed {
		t.Fatalf("got %+v flushed=%v", text, flushed)
	}
	bin, _ := serve(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte{0x89, 'P', 'N', 'G'})
	}, &flushed)(context.Background(), ev)
	if !bin.IsBase64 || bin.Body != "iVBORw==" || bin.StatusCode != 200 {
		t.Fatalf("binary body not base64: %+v", bin)
	}
	b, _ := json.Marshal(bin)
	if string(b) != `{"statusCode":200,"headers":{"content-type":"image/png"},"body":"iVBORw==","isBase64Encoded":true}` {
		t.Fatalf("wire form: %s", b)
	}
}

func TestPanicAndBadEvent(t *testing.T) {
	var flushed bool
	got, err := serve(func(http.ResponseWriter, *http.Request) { panic("boom") }, &flushed)(context.Background(), load(t, "apigw_v2"))
	if err != nil || got.StatusCode != 500 || !flushed {
		t.Fatalf("panic: %+v %v flushed=%v", got, err, flushed)
	}
	bad := load(t, "apigw_v2")
	bad.Body = "%%"
	got, _ = serve(func(http.ResponseWriter, *http.Request) { t.Fatal("handler ran") }, &flushed)(context.Background(), bad)
	if got.StatusCode != 400 {
		t.Fatalf("bad event: %+v", got)
	}
}
