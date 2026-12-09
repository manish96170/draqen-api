package aws

import (
	"context"
	"errors"
	"strings"
	"time"

	awsv2 "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/translate"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

// Limits: Amazon Translate accepts 10000 bytes per text; 3000 characters stay below that for multi-byte scripts.
const (
	DefaultMaxChars    = 3000
	DefaultMaxSegs     = 20
	DefaultConcurrency = 4
	DefaultTimeout     = 15 * time.Second
	MaxConcurrency     = 16
	maxDetectTexts     = 16
	maxLangPages       = 5
	retryAttempts      = 2
)

// ErrConfig is returned by New for an unusable configuration.
var ErrConfig = errors.New("aws translate: invalid configuration")

// API is the part of the SDK client the adapter uses. *translate.Client implements it.
type API interface {
	TranslateText(ctx context.Context, in *translate.TranslateTextInput, opts ...func(*translate.Options)) (*translate.TranslateTextOutput, error)
	ImportTerminology(ctx context.Context, in *translate.ImportTerminologyInput, opts ...func(*translate.Options)) (*translate.ImportTerminologyOutput, error)
	ListLanguages(ctx context.Context, in *translate.ListLanguagesInput, opts ...func(*translate.Options)) (*translate.ListLanguagesOutput, error)
}

// NewClient builds the SDK client for cfg (region and credentials come from it) with two attempts per call.
func NewClient(cfg awsv2.Config, mut ...func(*translate.Options)) API {
	return translate.NewFromConfig(cfg, append([]func(*translate.Options){func(o *translate.Options) { o.RetryMaxAttempts = retryAttempts }}, mut...)...)
}

// Config configures one adapter. Client is required.
type Config struct {
	Client      API
	Timeout     time.Duration
	MaxChars    int
	MaxSegs     int
	Concurrency int
}

// Adapter implements providers.Translator.
type Adapter struct {
	api      API
	timeout  time.Duration
	maxChars int
	maxSegs  int
	conc     int
}

var _ providers.Translator = (*Adapter)(nil)

// New validates cfg.
func New(cfg Config) (*Adapter, error) {
	if cfg.Client == nil || cfg.Timeout < 0 || cfg.MaxChars < 0 || cfg.MaxSegs < 0 || cfg.Concurrency < 0 || cfg.Concurrency > MaxConcurrency {
		return nil, ErrConfig
	}
	a := &Adapter{api: cfg.Client, timeout: cfg.Timeout, maxChars: cfg.MaxChars, maxSegs: cfg.MaxSegs, conc: cfg.Concurrency}
	for _, f := range []struct {
		p *int
		d int
	}{{&a.maxChars, DefaultMaxChars}, {&a.maxSegs, DefaultMaxSegs}, {&a.conc, DefaultConcurrency}} {
		if *f.p == 0 {
			*f.p = f.d
		}
	}
	if a.timeout == 0 {
		a.timeout = DefaultTimeout
	}
	return a, nil
}

func (a *Adapter) Kind() providers.Kind { return providers.KindAWSTranslate }

// Caps: plain markup, detection (through source "auto"), native glossaries (custom terminologies), never local.
func (a *Adapter) Caps() providers.Caps {
	return providers.Caps{Markup: providers.MarkupPlain, MaxCharsPerReq: a.maxChars, MaxSegsPerReq: a.maxSegs,
		NativeGlossary: true, Detects: true, Langs: a.languages}
}

// Test lists the supported languages, which needs valid credentials and bills nothing.
func (a *Adapter) Test(ctx context.Context) error {
	l, err := a.languages(ctx)
	if err == nil && len(l) == 0 {
		return &Error{Class: errBadResponse}
	}
	return err
}

func (a *Adapter) languages(ctx context.Context) ([]string, error) {
	var out []string
	var token *string
	for page := 0; page < maxLangPages; page++ {
		cctx, cancel := context.WithTimeout(ctx, a.timeout)
		r, err := a.api.ListLanguages(cctx, &translate.ListLanguagesInput{NextToken: token})
		cancel()
		if err != nil {
			return nil, mapError(ctx, err)
		}
		for _, l := range r.Languages {
			if l.LanguageCode != nil && *l.LanguageCode != "" {
				out = append(out, strings.ToLower(*l.LanguageCode))
			}
		}
		if token = r.NextToken; token == nil {
			return out, nil
		}
	}
	return out, nil
}
