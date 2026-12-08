package deepl_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/deepl"
)

func TestEndpointSelection(t *testing.T) {
	cases := []struct{ key, plan, host string }{
		{"abc:fx", "", freeHost}, {"abc", "", proHost}, {"abc:fx", "pro", proHost}, {"abc", "free", freeHost},
	}
	for _, c := range cases {
		a, d := newRig(t, echoTranslate, func(cfg *deepl.Config) { cfg.Key, cfg.Plan = secret(c.key), c.plan })
		if _, err := a.Translate(t.Context(), providers.Request{Segments: []string{"a"}, Target: "fr"}); err != nil {
			t.Fatal(err)
		}
		if d.host[0] != c.host || !strings.HasPrefix(d.seen[0], "https://") {
			t.Errorf("%+v: %v", c, d.seen)
		}
	}
}

func TestNewValidates(t *testing.T) {
	for _, c := range []deepl.Config{{Key: secret("k")}, {Client: errDoer{}}, {Client: errDoer{}, Key: secret("k"), Plan: "gold"}, {Client: errDoer{}, Key: secret("k"), MaxSegs: -1}} {
		if _, err := deepl.New(c); !errors.Is(err, deepl.ErrConfig) {
			t.Errorf("%+v accepted", c)
		}
	}
}

func TestUsageTestAndLanguages(t *testing.T) {
	a, d := newRig(t, func(w http.ResponseWriter, _ *http.Request, c call) {
		switch c.Path {
		case "/v2/usage":
			reply(w, 200, `{"character_count":10,"character_limit":500000}`)
		case "/v2/languages":
			reply(w, 200, `[{"language":"EN-GB","name":"English"},{"language":"DE","name":"German"}]`)
		default:
			reply(w, 404, `{}`)
		}
	}, nil)
	if err := a.Test(t.Context()); err != nil {
		t.Fatal(err)
	}
	l, err := a.Caps().Langs(t.Context())
	if err != nil || len(l) != 2 || l[0] != "en-gb" {
		t.Fatalf("%v %v", l, err)
	}
	if d.calls()[1].Query != "type=target" || d.calls()[0].Header.Get("Authorization") == "" {
		t.Fatalf("%+v", d.calls())
	}
	bad, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, 200, `{}`) }, nil)
	if bad.Test(t.Context()) == nil {
		t.Fatal("usage without character_count passed")
	}
	deny, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, 403, `{}`) }, nil)
	if providers.Classify(deny.Test(t.Context())) != providers.ClassAuth {
		t.Fatal("403 is not auth")
	}
}

func TestDetectUnsupported(t *testing.T) {
	a, _ := newRig(t, echoTranslate, nil)
	if _, err := a.Detect(t.Context(), []string{"x"}); providers.Classify(err) != providers.ClassUnsupported {
		t.Fatal(err)
	}
}
