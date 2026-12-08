package libretranslate_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/libretranslate"
)

type bodyDoer struct {
	status int
	body   string
}

func (d bodyDoer) Do(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: d.status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(d.body))}, nil
}

// FuzzResponse feeds arbitrary server answers to Translate. Invariants: no panic; a nil error means one result per
// segment sent; a failed call has a class and its text is free of the request text and the body.
func FuzzResponse(f *testing.F) {
	for _, s := range []string{`{"translatedText":["a","b"]}`, `{"translatedText":["a",null],"detectedLanguage":[{"language":"en"}]}`, `{`, `[]`, `{"translatedText":"x"}`, `{"error":"x"}`, "\x00"} {
		f.Add(200, s)
		f.Add(400, s)
		f.Add(503, s)
	}
	f.Fuzz(func(t *testing.T, status int, body string) {
		a, err := libretranslate.New(libretranslate.Config{BaseURL: baseURL, Client: bodyDoer{status, body}})
		if err != nil {
			t.Fatal(err)
		}
		segs := []string{"alpha-request-text", "beta"}
		resp, err := a.Translate(t.Context(), providers.Request{Segments: segs, Target: "fr"})
		if err != nil {
			if providers.Classify(err) == providers.ClassNone || strings.Contains(err.Error(), "alpha-request-text") {
				t.Fatalf("bad error %v", err)
			}
			if len(body) > 6 && strings.Contains(err.Error(), body) {
				t.Fatalf("body echoed in %v", err)
			}
			return
		}
		if len(resp.Segments) != len(segs) || (resp.Errs != nil && len(resp.Errs) != len(segs)) {
			t.Fatalf("shape %+v", resp)
		}
	})
}
