package bedrock

import (
	"context"
	"errors"
	"regexp"
	"time"

	awsv2 "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

// Limits from the feature doc: 12000 characters and 40 segments per request.
const (
	DefaultMaxChars = 12000
	DefaultMaxSegs  = 40
	DefaultTimeout  = 60 * time.Second
	retryAttempts   = 2
)

// ErrConfig is returned by New for an unusable configuration.
var ErrConfig = errors.New("bedrock: invalid configuration")

var modelRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,255}$`)

// API is the part of the SDK client the adapter uses. *bedrockruntime.Client implements it.
type API interface {
	Converse(ctx context.Context, in *bedrockruntime.ConverseInput, opts ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error)
}

// NewClient builds the SDK client for cfg (region and credentials come from it) with two attempts per call.
func NewClient(cfg awsv2.Config, mut ...func(*bedrockruntime.Options)) API {
	return bedrockruntime.NewFromConfig(cfg, append([]func(*bedrockruntime.Options){func(o *bedrockruntime.Options) { o.RetryMaxAttempts = retryAttempts }}, mut...)...)
}

// Price is the model price in micro-USD per million tokens. A zero Price means "unknown": no cost is reported.
type Price struct{ InputMicrosPerMTok, OutputMicrosPerMTok int64 }

// Config configures one adapter. Client and ModelID are required. LocalOnly marks an in-region deployment that may
// receive text when external providers are not allowed (config.local_only).
type Config struct {
	Client    API
	ModelID   string
	Price     Price
	LocalOnly bool
	Timeout   time.Duration
	MaxChars  int
	MaxSegs   int
}

// Adapter implements providers.Translator.
type Adapter struct {
	api       API
	model     string
	price     Price
	localOnly bool
	timeout   time.Duration
	maxChars  int
	maxSegs   int
}

var _ providers.Translator = (*Adapter)(nil)

// New validates cfg.
func New(cfg Config) (*Adapter, error) {
	if cfg.Client == nil || !modelRe.MatchString(cfg.ModelID) || cfg.Timeout < 0 || cfg.MaxChars < 0 || cfg.MaxSegs < 0 ||
		cfg.Price.InputMicrosPerMTok < 0 || cfg.Price.OutputMicrosPerMTok < 0 {
		return nil, ErrConfig
	}
	a := &Adapter{api: cfg.Client, model: cfg.ModelID, price: cfg.Price, localOnly: cfg.LocalOnly, timeout: cfg.Timeout,
		maxChars: cfg.MaxChars, maxSegs: cfg.MaxSegs}
	if a.timeout == 0 {
		a.timeout = DefaultTimeout
	}
	if a.maxChars == 0 {
		a.maxChars = DefaultMaxChars
	}
	if a.maxSegs == 0 {
		a.maxSegs = DefaultMaxSegs
	}
	return a, nil
}

func (a *Adapter) Kind() providers.Kind { return providers.KindBedrock }

// Caps: plain markup, no detection, no native glossary.
func (a *Adapter) Caps() providers.Caps {
	return providers.Caps{Markup: providers.MarkupPlain, MaxCharsPerReq: a.maxChars, MaxSegsPerReq: a.maxSegs, LocalOnly: a.localOnly}
}

// Detect is not supported: the model is not asked to detect languages.
func (a *Adapter) Detect(context.Context, []string) ([]providers.Detection, error) {
	return nil, &Error{Class: providers.ErrUnsupported}
}

// SyncGlossary is not supported: terms travel as placeholders.
func (a *Adapter) SyncGlossary(context.Context, providers.NativeGlossary) (string, error) {
	return "", &Error{Class: providers.ErrUnsupported}
}

// Test translates one short fixed word, which needs model access and costs a few tokens.
func (a *Adapter) Test(ctx context.Context) error {
	res, err := a.Translate(ctx, providers.Request{Segments: []string{"ok"}, Source: "en", Target: "fr", Markup: providers.MarkupPlain})
	if err != nil {
		return err
	}
	if res.Errs != nil && res.Errs[0] != nil {
		return res.Errs[0]
	}
	return nil
}
