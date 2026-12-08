package libretranslate_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/integrations/safehttp"
	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/libretranslate"
)

const secretText = "very secret customer sentence"

func TestStatusMapping(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   providers.Class
	}{
		{400, `{"error":"Invalid API key"}`, providers.ClassAuth},
		{400, `{"error":"fr is not supported"}`, providers.ClassBadLang},
		{400, `{"error":"Text length exceeds limit of 5000 characters"}`, providers.ClassTooLarge},
		{400, `{"error":"other"}`, providers.ClassUnsupported},
		{401, ``, providers.ClassAuth},
		{403, ``, providers.ClassAuth},
		{404, ``, providers.ClassUnsupported},
		{413, ``, providers.ClassTooLarge},
		{429, ``, providers.ClassTransient},
		{500, ``, providers.ClassTransient},
		{503, ``, providers.ClassTransient},
		{302, ``, providers.ClassTransient},
	}
	for _, c := range cases {
		a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) {
			if c.status == 302 {
				w.Header().Set("Location", "https://elsewhere.example.test/translate")
			}
			reply(w, c.status, strings.Replace(`{"error":"echo SECRET"}`, "SECRET", secretText, 1)+c.body)
		}, func(cfg *libretranslate.Config) { cfg.APIKey = secret(fixtureAuth) })
		_, err := a.Translate(t.Context(), providers.Request{Segments: []string{secretText}, Target: "fr"})
		if providers.Classify(err) != c.want {
			t.Errorf("%d %s: class %v err %v", c.status, c.body, providers.Classify(err), err)
		}
		noText(t, err, secretText, "echo")
		var e *libretranslate.Error
		if !errors.As(err, &e) || e.Status != c.status {
			t.Errorf("%d: no status in %v", c.status, err)
		}
	}
}

func TestRetryAfter(t *testing.T) {
	for hdr, want := range map[string]time.Duration{"7": 7 * time.Second, "999999": time.Hour, "junk": 0, "": 0} {
		a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) {
			if hdr != "" {
				w.Header().Set("Retry-After", hdr)
			}
			reply(w, 429, `{}`)
		}, nil)
		_, err := a.Translate(t.Context(), providers.Request{Segments: []string{"a"}, Target: "fr"})
		var e *libretranslate.Error
		if !errors.As(err, &e) || e.RetryAfter != want || !errors.Is(err, providers.ErrTransient) {
			t.Errorf("%q: %v retry=%v", hdr, err, e)
		}
	}
}

func TestContextCancelAndTimeout(t *testing.T) {
	release := make(chan struct{})
	a, _ := newRig(t, func(w http.ResponseWriter, r *http.Request, _ call) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}, func(c *libretranslate.Config) { c.Timeout = 80 * time.Millisecond })
	t.Cleanup(func() { close(release) })
	req := providers.Request{Segments: []string{secretText}, Target: "fr"}

	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(20*time.Millisecond, cancel)
	_, err := a.Translate(ctx, req)
	if providers.Classify(err) != providers.ClassCanceled {
		t.Fatalf("cancel: %v", err)
	}
	_, err = a.Translate(t.Context(), req)
	if providers.Classify(err) != providers.ClassTransient || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout: %v", err)
	}
	noText(t, err, secretText)
	short, cancel2 := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel2()
	if _, err = a.Translate(short, req); providers.Classify(err) != providers.ClassTransient {
		t.Fatalf("caller deadline: %v", err)
	}
}

type errDoer struct{ err error }

func (d errDoer) Do(*http.Request) (*http.Response, error) { return nil, d.err }

func TestTransportErrorsAreSanitised(t *testing.T) {
	cases := map[error]providers.Class{
		safehttp.ErrHostBlocked:      providers.ClassUnsupported,
		safehttp.ErrTLSFailed:        providers.ClassUnsupported,
		safehttp.ErrResponseTooLarge: providers.ClassTransient,
		safehttp.ErrBreakerOpen:      providers.ClassTransient,
		&safehttp.RetryAfterError{Until: time.Now().Add(time.Minute)}: providers.ClassTransient,
		errors.New("dial tcp 10.1.2.3:443: " + secretText):            providers.ClassTransient,
	}
	for in, want := range cases {
		a, err := libretranslate.New(libretranslate.Config{BaseURL: baseURL, Client: errDoer{in}})
		if err != nil {
			t.Fatal(err)
		}
		_, err = a.Translate(t.Context(), providers.Request{Segments: []string{secretText}, Target: "fr"})
		if providers.Classify(err) != want || strings.Contains(err.Error(), "10.1.2.3") || strings.Contains(err.Error(), secretText) {
			t.Errorf("%v: class %v err %v", in, providers.Classify(err), err)
		}
	}
}

func TestMalformedAndOversizeBodies(t *testing.T) {
	huge := `{"translatedText":["` + strings.Repeat("x", 3<<20) + `"]}`
	for _, body := range []string{`{`, `[]`, `null`, `{"translatedText":["a"]} trailing`, `<html>`, huge} {
		a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, 200, body) }, nil)
		_, err := a.Translate(t.Context(), providers.Request{Segments: []string{"a"}, Target: "fr"})
		if !errors.Is(err, providers.ErrBadResponse) {
			t.Errorf("%.20s: %v", body, err)
		}
	}
}

func TestSecretFailureIsAuthAndNoCall(t *testing.T) {
	a, d := newRig(t, echoTranslate, func(c *libretranslate.Config) {
		c.APIKey = func(context.Context) (string, error) { return "", errors.New("vault says " + fixtureAuth) }
	})
	_, err := a.Translate(t.Context(), providers.Request{Segments: []string{"a"}, Target: "fr"})
	if providers.Classify(err) != providers.ClassAuth || len(d.calls()) != 0 {
		t.Fatalf("%v", err)
	}
	noText(t, err)
}

func TestNewValidates(t *testing.T) {
	ok := errDoer{}
	for _, u := range []string{"", "http://lt.example.test", "https://u:p@lt.example.test", "https://lt.example.test?x=1", "https://lt.example.test#f", "ftp://x", "https://"} {
		if _, err := libretranslate.New(libretranslate.Config{BaseURL: u, Client: ok}); !errors.Is(err, libretranslate.ErrConfig) {
			t.Errorf("%q accepted", u)
		}
	}
	if _, err := libretranslate.New(libretranslate.Config{BaseURL: baseURL}); err == nil {
		t.Error("nil client accepted")
	}
	if _, err := libretranslate.New(libretranslate.Config{BaseURL: baseURL + "/lt/", Client: ok}); err != nil {
		t.Error(err)
	}
}
