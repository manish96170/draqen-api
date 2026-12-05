package adapters

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestOversizedBodyIsAControlled502AndNeverBufferedPastTheCap(t *testing.T) {
	var flushed bool
	var werr error
	var wrote int
	h := APIGWHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		for range 100 { // a handler that keeps writing stops at the first refused write
			n, err := w.Write([]byte(strings.Repeat("x", 1000)))
			wrote += n
			if werr = err; err != nil {
				return
			}
		}
	}), APIGWOptions{MaxBody: 2500, Flush: func(context.Context) { flushed = true }})
	got, err := h(context.Background(), load(t, "apigw_v2"))
	if err != nil || got.StatusCode != http.StatusBadGateway || !flushed || got.IsBase64 || strings.Contains(got.Body, "xxx") {
		t.Fatalf("%+v %v flushed=%v", got, err, flushed)
	}
	if !errors.Is(werr, ErrResponseTooLarge) || wrote > 2500 {
		t.Fatalf("write error %v after %d bytes", werr, wrote)
	}
}

func TestBodyAtTheCapPasses(t *testing.T) {
	h := APIGWHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("0123456789")) }), APIGWOptions{MaxBody: 10})
	if got, _ := h(context.Background(), load(t, "apigw_v2")); got.StatusCode != http.StatusOK {
		t.Fatalf("%+v", got)
	}
}
