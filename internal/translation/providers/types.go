package providers

import "context"

// Kind names the provider technology.
type Kind string

const (
	KindLibreTranslate Kind = "libretranslate"
	KindGoogle         Kind = "google"
	KindAWSTranslate   Kind = "aws_translate"
	KindDeepL          Kind = "deepl"
	KindBedrock        Kind = "bedrock"
)

// Valid reports whether k is a known provider kind.
func (k Kind) Valid() bool {
	switch k {
	case KindLibreTranslate, KindGoogle, KindAWSTranslate, KindDeepL, KindBedrock:
		return true
	}
	return false
}

// MarkupMode says how a provider treats placeholders.
type MarkupMode string

const (
	MarkupPlain MarkupMode = "plain"
	MarkupXML   MarkupMode = "xml"
)

// Caps are the static limits and traits of one provider. LocalOnly marks an internal provider (self-hosted or in-region):
// the only kind that may receive text when external providers are not allowed.
type Caps struct {
	Markup         MarkupMode
	MaxCharsPerReq int
	MaxSegsPerReq  int
	NativeGlossary bool
	Detects        bool
	Langs          func(ctx context.Context) ([]string, error)
	LocalOnly      bool
}

// Request is one batch. Segments are already protected (placeholders in them). Source "" means auto-detect.
type Request struct {
	Segments         []string
	Source           string
	Target           string
	Markup           MarkupMode
	Formality        string
	NativeGlossaryID string
	Hint             string
}

// Response is the per-segment result of one call. Segments has the length of the request. Errs is nil when every
// segment succeeded, else it has the same length with a nil entry per success; a failed segment keeps its error class.
type Response struct {
	Segments    []string
	Detected    []string
	Errs        []error
	BilledChars int
	CostMicros  *int64
}

// Detection is one language detection result.
type Detection struct {
	Lang       string
	Confidence float64
}

// NativeGlossary is a provider-side glossary to sync.
type NativeGlossary struct {
	ID    string
	Pairs map[string]string
}

// Translator is implemented by each adapter. Implementations map their errors to the classes in errors.go.
type Translator interface {
	Kind() Kind
	Caps() Caps
	Translate(ctx context.Context, r Request) (Response, error)
	Detect(ctx context.Context, texts []string) ([]Detection, error)
	SyncGlossary(ctx context.Context, g NativeGlossary) (string, error)
	Test(ctx context.Context) error
}
