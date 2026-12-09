package google_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/google"
)

func TestStatusClassification(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   providers.Class
	}{
		{401, `{}`, providers.ClassAuth}, {403, `{"error":{"status":"PERMISSION_DENIED"}}`, providers.ClassAuth},
		{403, `{"error":{"message":"Quota exceeded"}}`, providers.ClassQuota}, {403, `rateLimitExceeded`, providers.ClassQuota},
		{413, ``, providers.ClassTooLarge}, {400, `target language is not supported`, providers.ClassBadLang},
		{400, `bad field`, providers.ClassUnsupported}, {404, ``, providers.ClassUnsupported},
		{429, ``, providers.ClassTransient}, {500, ``, providers.ClassTransient}, {503, ``, providers.ClassTransient},
		{302, ``, providers.ClassTransient},
	}
	for _, c := range cases {
		a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, c.status, c.body) }, nil)
		_, err := a.Translate(t.Context(), req(providers.MarkupPlain, "secret segment text"))
		if got := providers.Classify(err); got != c.want {
			t.Errorf("%d %q: class %v want %v (%v)", c.status, c.body, got, c.want, err)
		}
	}
}

func TestErrorsLeakNothing(t *testing.T) {
	const text = "private customer sentence"
	body := `{"error":{"message":"` + text + ` ` + fixtureToken + `"}}`
	for _, st := range []int{400, 401, 403, 429, 500} {
		a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, st, body) }, nil)
		_, err := a.Translate(t.Context(), req(providers.MarkupPlain, text))
		if err == nil || strings.Contains(err.Error(), text) || strings.Contains(err.Error(), fixtureToken) {
			t.Fatalf("%d: %v", st, err)
		}
	}
}

func TestRetryAfterParsed(t *testing.T) {
	a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) {
		w.Header().Set("Retry-After", "7")
		reply(w, 429, `{}`)
	}, nil)
	_, err := a.Translate(t.Context(), req(providers.MarkupPlain, "a"))
	var e *google.Error
	if !errors.As(err, &e) || e.RetryAfter != 7*time.Second || e.Status != 429 {
		t.Fatalf("%v", err)
	}
}

func TestTokenFailuresAreAuthAndRedacted(t *testing.T) {
	for name, tok := range map[string]google.Token{
		"error":  func(context.Context) (string, error) { return "", errors.New("vault says " + fixtureToken) },
		"empty":  func(context.Context) (string, error) { return "", nil },
		"inject": func(context.Context) (string, error) { return "a\r\nX-Evil: 1", nil },
	} {
		a, d := newRig(t, echo, func(c *google.Config) { c.Token = tok })
		_, err := a.Translate(t.Context(), req(providers.MarkupPlain, "a"))
		if providers.Classify(err) != providers.ClassAuth || strings.Contains(err.Error(), fixtureToken) || len(d.seen()) != 0 {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestTransportErrorDropsText(t *testing.T) {
	a, _ := newRig(t, echo, func(c *google.Config) {
		c.Client = failDoer{errors.New("dial " + fixtureToken + " refused")}
	})
	_, err := a.Translate(t.Context(), req(providers.MarkupPlain, "a"))
	if providers.Classify(err) != providers.ClassTransient || strings.Contains(err.Error(), fixtureToken) {
		t.Fatalf("%v", err)
	}
}

type failDoer struct{ err error }

func (f failDoer) Do(*http.Request) (*http.Response, error) { return nil, f.err }

func TestNewRejectsBadConfig(t *testing.T) {
	ok := func(context.Context) (string, error) { return "t", nil }
	for _, c := range []google.Config{{}, {Client: failDoer{}, Token: ok}, {Client: failDoer{}, Token: ok, Project: "a/b"},
		{Client: failDoer{}, Token: ok, Project: "p", Location: "x y"}, {Client: failDoer{}, Token: ok, Project: "p", MaxChars: -1}} {
		if _, err := google.New(c); !errors.Is(err, google.ErrConfig) {
			t.Errorf("%+v accepted", c)
		}
	}
}
