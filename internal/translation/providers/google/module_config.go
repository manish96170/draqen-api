package google

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/translation/providers"
)

// Limits: v3 advises at most 30000 code points per request; 5000 is the effective default. At most 128 contents.
const (
	DefaultMaxChars = 5000
	DefaultMaxSegs  = 128
	DefaultTimeout  = 10 * time.Second
	maxBodyBytes    = 4 << 20
	maxDetectTexts  = 32
	baseURL         = "https://translation.googleapis.com"
)

// ErrConfig is returned by New for an unusable configuration.
var ErrConfig = errors.New("google: invalid configuration")

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Doer sends one HTTP request. Production passes the F20 safehttp client.
type Doer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Token resolves an OAuth2 access token at call time. The value is never logged or returned in an error.
type Token func(ctx context.Context) (string, error)

// Config configures one adapter. Client, Token and Project are required. Location defaults to "global".
type Config struct {
	Client   Doer
	Token    Token
	Project  string
	Location string
	Timeout  time.Duration
	MaxChars int
	MaxSegs  int
	Clock    clock.Clock
}

// Adapter implements providers.Translator.
type Adapter struct {
	doer     Doer
	token    Token
	parent   string
	timeout  time.Duration
	maxChars int
	maxSegs  int
	clk      clock.Clock
}

var _ providers.Translator = (*Adapter)(nil)

// New validates cfg.
func New(cfg Config) (*Adapter, error) {
	if cfg.Location == "" {
		cfg.Location = "global"
	}
	if cfg.Client == nil || cfg.Token == nil || !idRe.MatchString(cfg.Project) || !idRe.MatchString(cfg.Location) ||
		cfg.MaxChars < 0 || cfg.MaxSegs < 0 || cfg.Timeout < 0 {
		return nil, ErrConfig
	}
	a := &Adapter{doer: cfg.Client, token: cfg.Token, parent: "/v3/projects/" + cfg.Project + "/locations/" + cfg.Location,
		timeout: cfg.Timeout, maxChars: cfg.MaxChars, maxSegs: cfg.MaxSegs, clk: cfg.Clock}
	a.timeout = orDefault(a.timeout, DefaultTimeout)
	a.maxChars, a.maxSegs = orDefault(a.maxChars, DefaultMaxChars), orDefault(a.maxSegs, DefaultMaxSegs)
	if a.clk == nil {
		a.clk = clock.System()
	}
	return a, nil
}

func orDefault[T int | time.Duration](v, d T) T {
	if v == 0 {
		return d
	}
	return v
}

func (a *Adapter) Kind() providers.Kind { return providers.KindGoogle }

// Caps: HTML markup, detection, no native glossary, never local.
func (a *Adapter) Caps() providers.Caps {
	return providers.Caps{Markup: providers.MarkupXML, MaxCharsPerReq: a.maxChars, MaxSegsPerReq: a.maxSegs,
		Detects: true, Langs: a.languages}
}

// SyncGlossary is unsupported: Google glossaries need a storage bucket (D-F24-1).
func (a *Adapter) SyncGlossary(context.Context, providers.NativeGlossary) (string, error) {
	return "", &Error{Class: providers.ErrUnsupported}
}

// Test lists the supported languages, which needs valid credentials and bills nothing.
func (a *Adapter) Test(ctx context.Context) error {
	l, err := a.languages(ctx)
	if err == nil && len(l) == 0 {
		return &Error{Class: errBadResponse}
	}
	return err
}
