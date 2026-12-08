package deepl_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/integrations/safehttp"
	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/deepl"
)

const secretText = "very secret customer sentence"

func TestStatusMapping(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   providers.Class
	}{
		{400, `{"message":"Value for 'target_lang' not supported."}`, providers.ClassBadLang},
		{400, `{"message":"other"}`, providers.ClassUnsupported},
		{401, ``, providers.ClassAuth},
		{403, ``, providers.ClassAuth},
		{404, ``, providers.ClassUnsupported},
		{413, ``, providers.ClassTooLarge},
		{414, ``, providers.ClassTooLarge},
		{429, ``, providers.ClassTransient},
		{456, ``, providers.ClassQuota},
		{500, ``, providers.ClassTransient},
		{503, ``, providers.ClassTransient},
		{529, ``, providers.ClassTransient},
		{302, ``, providers.ClassTransient},
	}
	for _, c := range cases {
		a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) {
			if c.status == 302 {
				w.Header().Set("Location", "https://elsewhere.example.test/v2/translate")
			}
			reply(w, c.status, c.body+` {"message":"echo `+secretText+`"}`)
		}, nil)
		_, err := a.Translate(t.Context(), providers.Request{Segments: []string{secretText}, Target: "fr"})
		if providers.Classify(err) != c.want {
			t.Errorf("%d: class %v err %v", c.status, providers.Classify(err), err)
		}
		noText(t, err, secretText, "echo")
		var e *deepl.Error
		if !errors.As(err, &e) || e.Status != c.status {
			t.Errorf("%d: no status in %v", c.status, err)
		}
	}
}

func TestQuotaIsPermanentAndDistinct(t *testing.T) {
	a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, deepl.StatusQuotaExceeded, `{}`) }, nil)
	_, err := a.Translate(t.Context(), providers.Request{Segments: []string{"a"}, Target: "fr"})
	c := providers.Classify(err)
	if c != providers.ClassQuota || c.Retryable() || c.CountsForBreaker() || !errors.Is(err, providers.ErrQuota) {
		t.Fatalf("%v %v", c, err)
	}
}

func TestRetryAfter(t *testing.T) {
	for hdr, want := range map[string]time.Duration{"3": 3 * time.Second, "99999": time.Hour, "": 0} {
		a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) {
			if hdr != "" {
				w.Header().Set("Retry-After", hdr)
			}
			reply(w, 429, `{}`)
		}, nil)
		_, err := a.Translate(t.Context(), providers.Request{Segments: []string{"a"}, Target: "fr"})
		var e *deepl.Error
		if !errors.As(err, &e) || e.RetryAfter != want {
			t.Errorf("%q: %v", hdr, err)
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
	}, func(c *deepl.Config) { c.Timeout = 80 * time.Millisecond })
	t.Cleanup(func() { close(release) })
	req := providers.Request{Segments: []string{secretText}, Target: "fr"}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(20*time.Millisecond, cancel)
	if _, err := a.Translate(ctx, req); providers.Classify(err) != providers.ClassCanceled {
		t.Fatalf("cancel: %v", err)
	}
	_, err := a.Translate(t.Context(), req)
	if providers.Classify(err) != providers.ClassTransient || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout: %v", err)
	}
	noText(t, err, secretText)
}

type errDoer struct{ err error }

func (d errDoer) Do(*http.Request) (*http.Response, error) { return nil, d.err }

func TestTransportErrorsAreSanitised(t *testing.T) {
	cases := map[error]providers.Class{
		safehttp.ErrHostBlocked:      providers.ClassUnsupported,
		safehttp.ErrTLSFailed:        providers.ClassUnsupported,
		safehttp.ErrResponseTooLarge: providers.ClassTransient,
		&safehttp.RetryAfterError{Until: time.Now().Add(time.Minute)}: providers.ClassTransient,
		errors.New("dial tcp 10.1.2.3:443: " + secretText):            providers.ClassTransient,
	}
	for in, want := range cases {
		a, err := deepl.New(deepl.Config{Client: errDoer{in}, Key: secret(fixtureAuth)})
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
	huge := `{"translations":[{"text":"` + strings.Repeat("x", 3<<20) + `"}]}`
	for _, body := range []string{`{`, `[]`, `null`, `{"translations":[{"text":"a"}]} trailing`, `<html>`, huge} {
		a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, 200, body) }, nil)
		_, err := a.Translate(t.Context(), providers.Request{Segments: []string{"a"}, Target: "fr"})
		if !errors.Is(err, providers.ErrBadResponse) {
			t.Errorf("%.20s: %v", body, err)
		}
	}
}

func TestKeyProblems(t *testing.T) {
	for _, k := range []string{"", "bad key", "bad\r\nX-Evil: 1", "caf\u00e9"} {
		a, d := newRig(t, echoTranslate, func(c *deepl.Config) { c.Key = secret(k) })
		_, err := a.Translate(t.Context(), providers.Request{Segments: []string{"a"}, Target: "fr"})
		if providers.Classify(err) != providers.ClassAuth || len(d.calls()) != 0 {
			t.Errorf("%q: %v", k, err)
		}
	}
	a, d := newRig(t, echoTranslate, func(c *deepl.Config) {
		c.Key = func(context.Context) (string, error) { return "", errors.New("vault says " + fixtureAuth) }
	})
	_, err := a.Translate(t.Context(), providers.Request{Segments: []string{"a"}, Target: "fr"})
	if providers.Classify(err) != providers.ClassAuth || len(d.calls()) != 0 {
		t.Fatal(err)
	}
	noText(t, err)
}
