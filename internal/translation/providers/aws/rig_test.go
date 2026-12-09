package aws_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/translate"
	"github.com/aws/smithy-go"

	tr "github.com/manish96170/draqen-api/internal/translation/providers/aws"
)

// Fixture secrets are assembled at run time so no secret-like literal sits in the source.
var fixtureSecret = strings.Join([]string{"fixture", "secret", "0000"}, "/")

type call struct {
	Ctx  context.Context
	Op   string
	Body map[string]any
}

// handler answers one call with an output struct pointer or an error.
type handler func(c call) (any, error)

// fake is an API that records the calls (inputs as JSON maps) and answers through the handler. The SDK talks CBOR on
// the wire, so the wire format is the SDK's to test; the adapter is tested at the API seam.
type fake struct {
	h     handler
	mu    sync.Mutex
	calls []call
}

func (f *fake) seen() []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]call(nil), f.calls...)
}

func (f *fake) do(ctx context.Context, op string, in any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c := call{Ctx: ctx, Op: op, Body: map[string]any{}}
	b, _ := json.Marshal(in)
	_ = json.Unmarshal(b, &c.Body)
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.mu.Unlock()
	return f.h(c)
}

func (f *fake) TranslateText(ctx context.Context, in *translate.TranslateTextInput, _ ...func(*translate.Options)) (*translate.TranslateTextOutput, error) {
	o, err := f.do(ctx, "TranslateText", in)
	if err != nil {
		return nil, err
	}
	return o.(*translate.TranslateTextOutput), nil
}

func (f *fake) ImportTerminology(ctx context.Context, in *translate.ImportTerminologyInput, _ ...func(*translate.Options)) (*translate.ImportTerminologyOutput, error) {
	o, err := f.do(ctx, "ImportTerminology", in)
	if err != nil {
		return nil, err
	}
	return o.(*translate.ImportTerminologyOutput), nil
}

func (f *fake) ListLanguages(ctx context.Context, in *translate.ListLanguagesInput, _ ...func(*translate.Options)) (*translate.ListLanguagesOutput, error) {
	o, err := f.do(ctx, "ListLanguages", in)
	if err != nil {
		return nil, err
	}
	return o.(*translate.ListLanguagesOutput), nil
}

func newFake(h handler) *fake { return &fake{h: h} }

func failWith(code, msg string) handler {
	return func(call) (any, error) {
		return nil, &smithy.GenericAPIError{Code: code, Message: msg, Fault: smithy.FaultClient}
	}
}

// echo translates by prefixing "[DE]" and reporting source "fr" for auto.
func echo(c call) (any, error) {
	text, _ := c.Body["Text"].(string)
	src, _ := c.Body["SourceLanguageCode"].(string)
	if src == "auto" {
		src = "fr"
	}
	out := "[DE]" + text
	return &translate.TranslateTextOutput{TranslatedText: &out, SourceLanguageCode: &src}, nil
}

func newAdapter(t *testing.T, c tr.API, mut func(*tr.Config)) *tr.Adapter {
	t.Helper()
	cfg := tr.Config{Client: c}
	if mut != nil {
		mut(&cfg)
	}
	a, err := tr.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return a
}
