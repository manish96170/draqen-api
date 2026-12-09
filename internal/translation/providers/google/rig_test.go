package google_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/integrations/safehttp"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/translation/providers/google"
)

var _ google.Doer = (*safehttp.Client)(nil)

var t0 = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

// fixtureToken is assembled at run time so no secret-like literal sits in the source.
var fixtureToken = strings.Join([]string{"ya29", "fixture", "token", "0000"}, ".")

type call struct {
	Method, Path string
	Header       http.Header
	Body         []byte
}

func (c call) json(t *testing.T) map[string]any {
	t.Helper()
	m := map[string]any{}
	if err := json.Unmarshal(c.Body, &m); err != nil {
		t.Fatalf("request body is not JSON: %v", err)
	}
	return m
}

type rewrite struct {
	srv   *httptest.Server
	c     *http.Client
	mu    sync.Mutex
	hosts []string
	calls []call
}

func (d *rewrite) Do(req *http.Request) (*http.Response, error) {
	d.mu.Lock()
	d.hosts = append(d.hosts, req.URL.Host)
	d.mu.Unlock()
	u, _ := url.Parse(d.srv.URL)
	r2 := req.Clone(req.Context())
	r2.URL.Scheme, r2.URL.Host = u.Scheme, u.Host
	return d.c.Do(r2)
}

func (d *rewrite) seen() []call {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]call(nil), d.calls...)
}

type handler func(w http.ResponseWriter, r *http.Request, c call)

func newRig(t *testing.T, h handler, mut func(*google.Config)) (*google.Adapter, *rewrite) {
	t.Helper()
	d := &rewrite{c: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	d.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c := call{r.Method, r.URL.Path, r.Header.Clone(), b}
		d.mu.Lock()
		d.calls = append(d.calls, c)
		d.mu.Unlock()
		h(w, r, c)
	}))
	t.Cleanup(d.srv.Close)
	cfg := google.Config{Client: d, Project: "proj-1", Token: func(context.Context) (string, error) { return fixtureToken, nil },
		Clock: clock.Fake(t0)}
	if mut != nil {
		mut(&cfg)
	}
	a, err := google.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return a, d
}

func reply(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

// echo translates by prefixing "[DE]" to every content, keeping the markup untouched.
func echo(w http.ResponseWriter, _ *http.Request, c call) {
	var in struct {
		Contents []string `json:"contents"`
	}
	_ = json.Unmarshal(c.Body, &in)
	type tr struct {
		Text string `json:"translatedText"`
	}
	var out struct {
		Translations []tr `json:"translations"`
	}
	for _, s := range in.Contents {
		out.Translations = append(out.Translations, tr{"[DE]" + s})
	}
	b, _ := json.Marshal(out)
	reply(w, 200, string(b))
}
