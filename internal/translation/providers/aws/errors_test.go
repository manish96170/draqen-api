package aws_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	tr "github.com/manish96170/draqen-api/internal/translation/providers/aws"
)

func TestSDKErrorClassification(t *testing.T) {
	cases := map[string]struct {
		status int
		want   providers.Class
	}{
		"TooManyRequestsException": {400, providers.ClassTransient}, "ServiceUnavailableException": {503, providers.ClassTransient},
		"InternalServerException": {500, providers.ClassTransient}, "SomethingNew": {400, providers.ClassTransient},
		"LimitExceededException": {400, providers.ClassQuota}, "AccessDeniedException": {400, providers.ClassAuth},
		"UnrecognizedClientException": {400, providers.ClassAuth}, "InvalidSignatureException": {403, providers.ClassAuth},
		"UnsupportedLanguagePairException": {400, providers.ClassBadLang}, "TextSizeLimitExceededException": {400, providers.ClassTooLarge},
		"InvalidRequestException": {400, providers.ClassUnsupported}, "ResourceNotFoundException": {400, providers.ClassUnsupported},
		"DetectedLanguageLowConfidenceException": {400, providers.ClassUnsupported},
	}
	for code, c := range cases {
		cl := newFake(failWith(code, "msg"))
		res, err := newAdapter(t, cl, nil).Translate(t.Context(), req("customer text"))
		if err != nil || res.Errs == nil || providers.Classify(res.Errs[0]) != c.want {
			t.Errorf("%s: %v %v", code, res.Errs, err)
		}
	}
}

func TestErrorsLeakNothing(t *testing.T) {
	const text = "private customer sentence"
	cl := newFake(failWith("InvalidRequestException", text+" "+fixtureSecret))
	res, _ := newAdapter(t, cl, nil).Translate(t.Context(), req(text))
	msg := res.Errs[0].Error()
	for _, bad := range []string{text, fixtureSecret} {
		if strings.Contains(msg, bad) {
			t.Fatalf("error leaks %q: %s", bad, msg)
		}
	}
	var e *tr.Error
	if !errors.As(res.Errs[0], &e) || e.Code != "InvalidRequestException" {
		t.Fatalf("%v", res.Errs[0])
	}
}

func TestPlainErrorIsTransientAndRedacted(t *testing.T) {
	cl := newFake(func(call) (any, error) { return nil, errors.New("dial 10.0.0.1 " + fixtureSecret + " refused") })
	res, err := newAdapter(t, cl, nil).Translate(t.Context(), req("customer text"))
	if err != nil || providers.Classify(res.Errs[0]) != providers.ClassTransient || strings.Contains(res.Errs[0].Error(), fixtureSecret) {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestOddErrorCodeNotEchoed(t *testing.T) {
	cl := newFake(failWith("Bad Code with secret "+fixtureSecret, "m"))
	res, _ := newAdapter(t, cl, nil).Translate(t.Context(), req("x"))
	if strings.Contains(res.Errs[0].Error(), fixtureSecret) {
		t.Fatal(res.Errs[0])
	}
}

func TestNewRejectsBadConfig(t *testing.T) {
	cl := newFake(echo)
	for _, c := range []tr.Config{{}, {Client: cl, Concurrency: -1}, {Client: cl, Concurrency: tr.MaxConcurrency + 1},
		{Client: cl, MaxChars: -1}, {Client: cl, MaxSegs: -1}, {Client: cl, Timeout: -1}} {
		if _, err := tr.New(c); !errors.Is(err, tr.ErrConfig) {
			t.Errorf("%+v accepted", c)
		}
	}
}
