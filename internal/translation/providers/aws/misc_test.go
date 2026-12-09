package aws_test

import (
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/translate"
	"github.com/aws/aws-sdk-go-v2/service/translate/types"

	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	tr "github.com/manish96170/draqen-api/internal/translation/providers/aws"
)

func TestCode(t *testing.T) {
	for in, want := range map[string]string{"de": "de", "pt-BR": "pt", "pt-PT": "pt-PT", "EN-us": "en", "zh-Hans": "zh", "zh-TW": "zh-TW", "fr-CA": "fr-CA", "es-MX": "es-MX", "es-AR": "es"} {
		if got, err := tr.Code(in); err != nil || got != want {
			t.Errorf("%s: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"", "d", "de_DE", "de en"} {
		if _, err := tr.Code(in); !errors.Is(err, providers.ErrBadLang) {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestCapsAndRegistry(t *testing.T) {
	cl := newFake(echo)
	a := newAdapter(t, cl, nil)
	c := a.Caps()
	if a.Kind() != providers.KindAWSTranslate || c.Markup != providers.MarkupPlain || !c.Detects || !c.NativeGlossary || c.LocalOnly ||
		c.MaxCharsPerReq != tr.DefaultMaxChars || c.MaxSegsPerReq != tr.DefaultMaxSegs {
		t.Fatalf("%+v", c)
	}
	if err := providers.NewRegistry(nil, providers.BreakerConfig{}).Register("aws", 1, a); err != nil {
		t.Fatal(err)
	}
}

func TestLanguagesPagedAndTest(t *testing.T) {
	n := 0
	cl := newFake(func(c call) (any, error) {
		n++
		if n == 1 {
			return &translate.ListLanguagesOutput{Languages: []types.Language{{LanguageCode: aws.String("DE")}}, NextToken: aws.String("p2")}, nil
		}
		if c.Body["NextToken"] != "p2" {
			t.Errorf("token not passed: %v", c.Body)
		}
		return &translate.ListLanguagesOutput{Languages: []types.Language{{LanguageCode: aws.String("fr")}}}, nil
	})
	a := newAdapter(t, cl, nil)
	l, err := a.Caps().Langs(t.Context())
	if err != nil || len(l) != 2 || l[0] != "de" || l[1] != "fr" {
		t.Fatalf("%v %v", l, err)
	}
	empty := newFake(func(call) (any, error) { return &translate.ListLanguagesOutput{}, nil })
	if err := newAdapter(t, empty, nil).Test(t.Context()); !errors.Is(err, providers.ErrBadResponse) {
		t.Fatal(err)
	}
	bad := newFake(failWith("AccessDeniedException", "no"))
	if err := newAdapter(t, bad, nil).Test(t.Context()); !errors.Is(err, providers.ErrAuth) {
		t.Fatal(err)
	}
}

func TestDetectViaAuto(t *testing.T) {
	s := newFake(echo)
	cl := s
	a := newAdapter(t, cl, func(c *tr.Config) { c.MaxChars = 20 })
	got, err := a.Detect(t.Context(), []string{"bonjour", " "})
	b := s.seen()[0].Body
	if err != nil || got[0].Lang != "fr" || got[1].Lang != "" || len(s.seen()) != 1 || b["SourceLanguageCode"] != "auto" || b["TargetLanguageCode"] != "en" {
		t.Fatalf("%+v %v %v", got, err, b)
	}
	if _, err := a.Detect(t.Context(), make([]string, 17)); !errors.Is(err, providers.ErrTooLarge) {
		t.Fatal(err)
	}
	if _, err := a.Detect(t.Context(), []string{strings.Repeat("x", 21)}); !errors.Is(err, providers.ErrTooLarge) {
		t.Fatal(err)
	}
	denied := newFake(failWith("AccessDeniedException", "no"))
	if _, err := newAdapter(t, denied, nil).Detect(t.Context(), []string{"x"}); !errors.Is(err, providers.ErrAuth) {
		t.Fatal(err)
	}
}

func TestSyncGlossaryImportsCSV(t *testing.T) {
	s := newFake(func(call) (any, error) { return &translate.ImportTerminologyOutput{}, nil })
	a := newAdapter(t, s, nil)
	name, err := a.SyncGlossary(t.Context(), providers.NativeGlossary{ID: tr.GlossaryRef("en", "de", "team-terms"),
		Pairs: map[string]string{"b, \"quoted\"": "zwei", "a": "eins"}})
	if err != nil || name != "team-terms" {
		t.Fatalf("%q %v", name, err)
	}
	c := s.seen()[0]
	if c.Op != "ImportTerminology" || c.Body["Name"] != "team-terms" || c.Body["MergeStrategy"] != "OVERWRITE" {
		t.Fatalf("%+v", c)
	}
	td := c.Body["TerminologyData"].(map[string]any)
	file, _ := base64.StdEncoding.DecodeString(td["File"].(string))
	if td["Format"] != "CSV" || td["Directionality"] != "UNI" || string(file) != "en,de\na,eins\n\"b, \"\"quoted\"\"\",zwei\n" {
		t.Fatalf("%v %q", td, file)
	}
}

func TestSyncGlossaryRefusals(t *testing.T) {
	s := newFake(echo)
	cl := s
	a := newAdapter(t, cl, nil)
	ok := map[string]string{"a": "b"}
	big := map[string]string{}
	for i := 0; i < 5001; i++ {
		big[strings.Repeat("k", 5)+string(rune('a'+i%26))+strings.Repeat("z", i/26)] = "v"
	}
	cases := []struct {
		g    providers.NativeGlossary
		want error
	}{
		{providers.NativeGlossary{ID: "no-pair", Pairs: ok}, providers.ErrUnsupported},
		{providers.NativeGlossary{ID: "en:de:bad name", Pairs: ok}, providers.ErrUnsupported},
		{providers.NativeGlossary{ID: "en:de:n"}, providers.ErrUnsupported},
		{providers.NativeGlossary{ID: "en:de:n", Pairs: big}, providers.ErrUnsupported},
		{providers.NativeGlossary{ID: "en:en:n", Pairs: ok}, providers.ErrBadLang},
		{providers.NativeGlossary{ID: "e:de:n", Pairs: ok}, providers.ErrBadLang},
		{providers.NativeGlossary{ID: "en:de:n", Pairs: map[string]string{"a\nb": "c"}}, providers.ErrUnsupported},
		{providers.NativeGlossary{ID: "en:de:n", Pairs: map[string]string{"a": ""}}, providers.ErrUnsupported},
		{providers.NativeGlossary{ID: "en:de:n", Pairs: map[string]string{strings.Repeat("a", 201): "c"}}, providers.ErrUnsupported},
	}
	for i, c := range cases {
		if _, err := a.SyncGlossary(t.Context(), c.g); !errors.Is(err, c.want) {
			t.Errorf("case %d: %v", i, err)
		}
	}
	if len(s.seen()) != 0 {
		t.Fatal("a refused glossary reached the API")
	}
	denied := newFake(failWith("LimitExceededException", "x"))
	if _, err := newAdapter(t, denied, nil).SyncGlossary(t.Context(), providers.NativeGlossary{ID: "en:de:n", Pairs: ok}); !errors.Is(err, providers.ErrQuota) {
		t.Fatal(err)
	}
}

func TestNewClientBuilds(t *testing.T) {
	if tr.NewClient(aws.Config{Region: "eu-west-1"}) == nil {
		t.Fatal("nil client")
	}
}
