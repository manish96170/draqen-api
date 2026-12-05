package boot

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/bootest"
)

type event struct {
	N int `json:"n"`
}

func TestRunLambdaPostsResultsErrorsAndPanics(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	api := bootest.NewRuntime(t, cancel, `{"n":1}`, `{"n":2}`, `{"n":3}`)
	h := Typed(func(_ context.Context, e event) (event, error) {
		switch e.N {
		case 2:
			return event{}, errors.New("boom")
		case 3:
			panic("bad")
		}
		return event{N: e.N * 10}, nil
	})
	if err := RunLambda(ctx, api.Addr(), api.Client(), h); err != nil {
		t.Fatalf("RunLambda: %v", err)
	}
	got := api.Posted()
	if len(got) != 3 || got[0] != `response {"n":10}` || got[1] != `error {"errorMessage":"boom","errorType":"Error"}` || !strings.Contains(got[2], "handler panicked: bad") {
		t.Fatalf("posted %q", got)
	}
}

func TestTypedRejectsAMalformedEvent(t *testing.T) {
	h := Typed(func(context.Context, event) (event, error) { return event{}, nil })
	if _, err := h(context.Background(), []byte("{")); err == nil {
		t.Fatal("want an error")
	}
}

func TestInitErrorIsReported(t *testing.T) {
	var path, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		path, body = r.URL.Path, string(b)
	}))
	defer srv.Close()
	if err := InitError(context.Background(), strings.TrimPrefix(srv.URL, "http://"), srv.Client(), errors.New("no ports")); err != nil {
		t.Fatal(err)
	}
	if path != "/2018-06-01/runtime/init/error" || !strings.Contains(body, "no ports") {
		t.Errorf("%s %s", path, body)
	}
}
