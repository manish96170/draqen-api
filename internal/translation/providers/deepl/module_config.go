package deepl

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/translation/providers"
)

// Limits: DeepL advises at most 50 texts and 128 KiB of request body; 30000 characters stay below that in UTF-8.
const (
	DefaultMaxChars = 30000
	DefaultMaxSegs  = 50
	DefaultTimeout  = 10 * time.Second
	maxBodyBytes    = 2 << 20
	freeBase        = "https://api-free.deepl.com"
	proBase         = "https://api.deepl.com"
)

// ErrConfig is returned by New for an unusable configuration.
var ErrConfig = errors.New("deepl: invalid configuration")

// Doer sends one HTTP request. Production passes the F20 safehttp client.
type Doer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Secret resolves the auth key at call time. The value is never logged or returned in an error.
type Secret func(ctx context.Context) (string, error)

// Config configures one adapter. Client and Key are required. Plan is "", "free" or "pro": "" selects by the key
// suffix.
type Config struct {
	Client   Doer
	Key      Secret
	Plan     string
	Timeout  time.Duration
	MaxChars int
	MaxSegs  int
	Clock    clock.Clock
}

// Adapter implements providers.Translator.
type Adapter struct {
	doer     Doer
	key      Secret
	plan     string
	timeout  time.Duration
	maxChars int
	maxSegs  int
	clk      clock.Clock
}

var _ providers.Translator = (*Adapter)(nil)

// New validates cfg.
func New(cfg Config) (*Adapter, error) {
	if cfg.Client == nil || cfg.Key == nil || cfg.MaxChars < 0 || cfg.MaxSegs < 0 || cfg.Timeout < 0 ||
		(cfg.Plan != "" && cfg.Plan != "free" && cfg.Plan != "pro") {
		return nil, ErrConfig
	}
	a := &Adapter{doer: cfg.Client, key: cfg.Key, plan: cfg.Plan, timeout: cfg.Timeout, maxChars: cfg.MaxChars,
		maxSegs: cfg.MaxSegs, clk: cfg.Clock}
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

func (a *Adapter) Kind() providers.Kind { return providers.KindDeepL }

// Caps: XML markup, native glossaries, never local. DeepL has no detection endpoint (Translate reports the detected
// source language per segment instead).
func (a *Adapter) Caps() providers.Caps {
	return providers.Caps{Markup: providers.MarkupXML, MaxCharsPerReq: a.maxChars, MaxSegsPerReq: a.maxSegs,
		NativeGlossary: true, Langs: a.languages}
}

// Detect is not supported by DeepL.
func (a *Adapter) Detect(context.Context, []string) ([]providers.Detection, error) {
	return nil, &Error{Class: providers.ErrUnsupported}
}

// Test reads /v2/usage, which needs a valid key and costs no characters.
func (a *Adapter) Test(ctx context.Context) error {
	var u struct {
		Count *int64 `json:"character_count"`
	}
	if err := a.do(ctx, "GET", "/v2/usage", nil, &u); err != nil {
		return err
	}
	if u.Count == nil {
		return &Error{Class: errBadResponse}
	}
	return nil
}

// baseFor returns the endpoint of the key's plan.
func (a *Adapter) baseFor(key string) string {
	if a.plan == "free" || (a.plan == "" && strings.HasSuffix(key, ":fx")) {
		return freeBase
	}
	return proBase
}
