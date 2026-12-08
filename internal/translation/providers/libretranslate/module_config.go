package libretranslate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/translation/providers"
)

// Defaults of the LibreTranslate instance limits (F24 8.7: 5000 characters, 100 segments per request).
const (
	DefaultMaxChars = 5000
	DefaultMaxSegs  = 100
	DefaultTimeout  = 10 * time.Second
	maxBodyBytes    = 2 << 20
)

// ErrConfig is returned by New for an unusable configuration.
var ErrConfig = errors.New("libretranslate: invalid configuration")

// Doer sends one HTTP request. Production passes the F20 safehttp client.
type Doer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Secret resolves the API key at call time (a reference into the secret store, so rotation needs no restart).
// The value is never logged or returned in an error.
type Secret func(ctx context.Context) (string, error)

// Config configures one adapter. BaseURL is the instance root, for example https://lt.example.test, with an optional
// path prefix. Client is required. APIKey is optional.
type Config struct {
	BaseURL   string
	Client    Doer
	APIKey    Secret
	LocalOnly bool // the instance is self-hosted (only these receive text when external providers are not allowed)
	Timeout   time.Duration
	MaxChars  int
	MaxSegs   int
	Clock     clock.Clock
}

// Adapter implements providers.Translator.
type Adapter struct {
	base     string
	doer     Doer
	key      Secret
	local    bool
	timeout  time.Duration
	maxChars int
	maxSegs  int
	clk      clock.Clock
}

var _ providers.Translator = (*Adapter)(nil)

// New validates cfg: an https URL without credentials, query or fragment, and a client.
func New(cfg Config) (*Adapter, error) {
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || cfg.Client == nil || u.Scheme != "https" || u.Host == "" || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" || cfg.MaxChars < 0 || cfg.MaxSegs < 0 || cfg.Timeout < 0 {
		return nil, ErrConfig
	}
	a := &Adapter{base: strings.TrimRight(u.String(), "/"), doer: cfg.Client, key: cfg.APIKey, local: cfg.LocalOnly,
		timeout: cfg.Timeout, maxChars: cfg.MaxChars, maxSegs: cfg.MaxSegs, clk: cfg.Clock}
	if a.timeout == 0 {
		a.timeout = DefaultTimeout
	}
	if a.maxChars == 0 {
		a.maxChars = DefaultMaxChars
	}
	if a.maxSegs == 0 {
		a.maxSegs = DefaultMaxSegs
	}
	if a.clk == nil {
		a.clk = clock.System()
	}
	return a, nil
}

func (a *Adapter) Kind() providers.Kind { return providers.KindLibreTranslate }

// Caps: HTML markup mode, language detection, no native glossary.
func (a *Adapter) Caps() providers.Caps {
	return providers.Caps{Markup: providers.MarkupXML, MaxCharsPerReq: a.maxChars, MaxSegsPerReq: a.maxSegs,
		Detects: true, Langs: a.languages, LocalOnly: a.local}
}

// SyncGlossary is not supported: LibreTranslate has no glossary API.
func (a *Adapter) SyncGlossary(context.Context, providers.NativeGlossary) (string, error) {
	return "", &Error{Class: providers.ErrUnsupported}
}

// Test checks that the instance answers /languages with a non-empty list.
func (a *Adapter) Test(ctx context.Context) error {
	l, err := a.languages(ctx)
	if err != nil {
		return err
	}
	if len(l) == 0 {
		return &Error{Class: errBadResponse}
	}
	return nil
}

func (a *Adapter) apiKey(ctx context.Context) (string, error) {
	if a.key == nil {
		return "", nil
	}
	k, err := a.key(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("libretranslate: %w", ctx.Err())
		}
		return "", &Error{Class: providers.ErrAuth}
	}
	return k, nil
}
