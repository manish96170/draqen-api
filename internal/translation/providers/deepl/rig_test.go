package deepl_test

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

	"github.com/manish96170/draqen-api/internal/integrations/safehttp"
	"github.com/manish96170/draqen-api/internal/translation/providers/deepl"
)

const (
	freeHost    = "api-free.deepl.com"
	proHost     = "api.deepl.com"
	fixtureAuth = "fixture-auth-0000:fx"
)

var _ deepl.Doer = (*safehttp.Client)(nil)

type call struct {
	Method, Path, Query string
	Header              http.Header
	Body                []byte
}

func (c call) json(t *testing.T) map[string]any {
	t.Helper()
	m := map[string]any{}
	if err := json.Unmarshal(c.Body, &m); err != nil {
		t.Fatalf("request body is not JSON: %v", err)
	}
	return m
}

// rewrite sends requests for baseURL to a local httptest server and never follows a redirect.
type rewrite struct {
	srv  *httptest.Server
	c    *http.Client
	mu   sync.Mutex
	seen []string
	host []string
	call []call
}

func (d *rewrite) Do(req *http.Request) (*http.Response, error) {
	d.mu.Lock()
	d.seen = append(d.seen, req.URL.String())
	d.host = append(d.host, req.URL.Host)
	d.mu.Unlock()
	u, _ := url.Parse(d.srv.URL)
	r2 := req.Clone(req.Context())
	r2.URL.Scheme, r2.URL.Host = u.Scheme, u.Host
	return d.c.Do(r2)
}

type handler func(w http.ResponseWriter, r *http.Request, c call)

func newRig(t *testing.T, h handler, mut func(*deepl.Config)) (*deepl.Adapter, *rewrite) {
	t.Helper()
	d := &rewrite{c: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	d.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c := call{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Clone(), b}
		d.mu.Lock()
		d.call = append(d.call, c)
		d.mu.Unlock()
		h(w, r, c)
	}))
	t.Cleanup(d.srv.Close)
	cfg := deepl.Config{Client: d, Key: secret(fixtureAuth)}
	if mut != nil {
		mut(&cfg)
	}
	a, err := deepl.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return a, d
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if s, ok := v.(string); ok {
		_, _ = io.WriteString(w, s)
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

// echoTranslate answers every /v2/translate with "[tgt] text" per segment.
func echoTranslate(w http.ResponseWriter, _ *http.Request, c call) {
	var in struct {
		Text   []string `json:"text"`
		Target string   `json:"target_lang"`
	}
	_ = json.Unmarshal(c.Body, &in)
	out := make([]map[string]string, len(in.Text))
	for i, s := range in.Text {
		out[i] = map[string]string{"detected_source_language": "EN", "text": "[" + in.Target + "] " + s}
	}
	reply(w, 200, map[string]any{"translations": out})
}

func (d *rewrite) calls() []call {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]call(nil), d.call...)
}

func secret(v string) deepl.Secret {
	return func(context.Context) (string, error) { return v, nil }
}

func noText(t *testing.T, err error, texts ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, s := range append(texts, fixtureAuth) {
		if s != "" && strings.Contains(err.Error(), s) {
			t.Fatalf("error text leaks %q: %v", s, err)
		}
	}
}
