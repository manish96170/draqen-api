package bedrock_test

import (
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	br "github.com/manish96170/draqen-api/internal/translation/providers/bedrock"
)

func TestCapsAndRegistry(t *testing.T) {
	a, _ := newAdapter(t, echo, nil)
	c := a.Caps()
	if a.Kind() != providers.KindBedrock || c.Markup != providers.MarkupPlain || c.Detects || c.NativeGlossary || c.LocalOnly ||
		c.MaxCharsPerReq != br.DefaultMaxChars || c.MaxSegsPerReq != br.DefaultMaxSegs {
		t.Fatalf("%+v", c)
	}
	loc, _ := newAdapter(t, echo, func(c *br.Config) { c.LocalOnly = true })
	if !loc.Caps().LocalOnly {
		t.Fatal("local_only not carried")
	}
	if err := providers.NewRegistry(nil, providers.BreakerConfig{}).Register("bedrock", 1, a); err != nil {
		t.Fatal(err)
	}
}

func TestUnsupportedOperations(t *testing.T) {
	a, f := newAdapter(t, echo, nil)
	if _, err := a.Detect(t.Context(), []string{"x"}); !errors.Is(err, providers.ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := a.SyncGlossary(t.Context(), providers.NativeGlossary{}); !errors.Is(err, providers.ErrUnsupported) {
		t.Fatal(err)
	}
	if len(f.seen()) != 0 {
		t.Fatal("unsupported operations must not call the model")
	}
}

func TestTest(t *testing.T) {
	a, f := newAdapter(t, echo, nil)
	if err := a.Test(t.Context()); err != nil || len(f.seen()) != 1 {
		t.Fatal(err)
	}
	denied, _ := newAdapter(t, failWith("AccessDeniedException", "no"), nil)
	if err := denied.Test(t.Context()); !errors.Is(err, providers.ErrAuth) {
		t.Fatal(err)
	}
	empty, _ := newAdapter(t, fixed(`{"items":[{"i":0,"t":""}]}`), nil)
	if err := empty.Test(t.Context()); !errors.Is(err, providers.ErrBadResponse) {
		t.Fatal(err)
	}
}

func TestNewRejectsBadConfig(t *testing.T) {
	f := &fake{}
	for _, c := range []br.Config{{}, {Client: f}, {Client: f, ModelID: "bad model"}, {Client: f, ModelID: "-x"},
		{Client: f, ModelID: model, Timeout: -1}, {Client: f, ModelID: model, MaxChars: -1}, {Client: f, ModelID: model, MaxSegs: -1},
		{Client: f, ModelID: model, Price: br.Price{InputMicrosPerMTok: -1}}} {
		if _, err := br.New(c); !errors.Is(err, br.ErrConfig) {
			t.Errorf("%+v accepted", c)
		}
	}
}

func TestNewClientBuilds(t *testing.T) {
	if br.NewClient(aws.Config{Region: "eu-west-1"}) == nil {
		t.Fatal("nil client")
	}
}
