package bedrock_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

func TestReplyAnyOrderAccepted(t *testing.T) {
	a, _ := newAdapter(t, fixed(`{"items":[{"i":1,"t":"zwei"},{"i":0,"t":"eins"}]}`), nil)
	res, err := a.Translate(t.Context(), req("one", "two"))
	if err != nil || res.Segments[0] != "eins" || res.Segments[1] != "zwei" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestMalformedRepliesAreTransient(t *testing.T) {
	for name, body := range map[string]string{
		"too few":     `{"items":[{"i":0,"t":"a"}]}`,
		"too many":    `{"items":[{"i":0,"t":"a"},{"i":1,"t":"b"},{"i":2,"t":"c"}]}`,
		"duplicate":   `{"items":[{"i":0,"t":"a"},{"i":0,"t":"b"}]}`,
		"range":       `{"items":[{"i":0,"t":"a"},{"i":2,"t":"b"}]}`,
		"negative":    `{"items":[{"i":0,"t":"a"},{"i":-1,"t":"b"}]}`,
		"unknown":     `{"items":[{"i":0,"t":"a"},{"i":1,"t":"b","x":1}]}`,
		"top unknown": `{"items":[{"i":0,"t":"a"},{"i":1,"t":"b"}],"note":"hi"}`,
		"trailing":    `{"items":[{"i":0,"t":"a"},{"i":1,"t":"b"}]} {}`,
		"fenced":      "```json\n{\"items\":[{\"i\":0,\"t\":\"a\"},{\"i\":1,\"t\":\"b\"}]}\n```",
		"prose":       `Sure! {"items":[]}`,
		"empty":       ``,
		"null":        `null`,
	} {
		a, _ := newAdapter(t, fixed(body), nil)
		_, err := a.Translate(t.Context(), req("one", "two"))
		if !errors.Is(err, providers.ErrTransient) || !errors.Is(err, providers.ErrBadResponse) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestEmptyItemFailsOnlyThatSegment(t *testing.T) {
	a, _ := newAdapter(t, fixed(`{"items":[{"i":0,"t":"eins"},{"i":1,"t":""}]}`), nil)
	res, err := a.Translate(t.Context(), req("one", "two"))
	if err != nil || res.Errs[0] != nil || !errors.Is(res.Errs[1], providers.ErrBadResponse) || res.BilledChars != 3 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestStopReasonsAndShapes(t *testing.T) {
	good := `{"items":[{"i":0,"t":"a"}]}`
	mod := func(f func(*bedrockruntime.ConverseOutput)) handler {
		return func(context.Context, *bedrockruntime.ConverseInput) (*bedrockruntime.ConverseOutput, error) {
			o := reply(good, 1, 1)
			f(o)
			return o, nil
		}
	}
	cases := map[string]struct {
		h    handler
		want error
	}{
		"max tokens": {mod(func(o *bedrockruntime.ConverseOutput) { o.StopReason = types.StopReasonMaxTokens }), providers.ErrBadResponse},
		"filtered":   {mod(func(o *bedrockruntime.ConverseOutput) { o.StopReason = types.StopReasonContentFiltered }), providers.ErrUnsupported},
		"guardrail":  {mod(func(o *bedrockruntime.ConverseOutput) { o.StopReason = types.StopReasonGuardrailIntervened }), providers.ErrUnsupported},
		"no message": {mod(func(o *bedrockruntime.ConverseOutput) { o.Output = nil }), providers.ErrBadResponse},
		"two blocks": {mod(func(o *bedrockruntime.ConverseOutput) {
			m := o.Output.(*types.ConverseOutputMemberMessage)
			m.Value.Content = append(m.Value.Content, &types.ContentBlockMemberText{Value: "x"})
		}), providers.ErrBadResponse},
		"non text": {mod(func(o *bedrockruntime.ConverseOutput) {
			o.Output.(*types.ConverseOutputMemberMessage).Value.Content = []types.ContentBlock{&types.ContentBlockMemberImage{}}
		}), providers.ErrBadResponse},
		"nil output": {func(context.Context, *bedrockruntime.ConverseInput) (*bedrockruntime.ConverseOutput, error) {
			return nil, nil
		}, providers.ErrBadResponse},
	}
	for name, c := range cases {
		a, _ := newAdapter(t, c.h, nil)
		if _, err := a.Translate(t.Context(), req("one")); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSDKErrorClassification(t *testing.T) {
	cases := map[string]providers.Class{
		"ThrottlingException": providers.ClassTransient, "ServiceUnavailableException": providers.ClassTransient,
		"ModelTimeoutException": providers.ClassTransient, "InternalServerException": providers.ClassTransient,
		"ModelNotReadyException": providers.ClassTransient, "Unknown": providers.ClassTransient,
		"ServiceQuotaExceededException": providers.ClassQuota, "AccessDeniedException": providers.ClassAuth,
		"ExpiredTokenException": providers.ClassAuth, "ResourceNotFoundException": providers.ClassUnsupported,
		"ValidationException": providers.ClassUnsupported,
	}
	for code, want := range cases {
		a, _ := newAdapter(t, failWith(code, "msg"), nil)
		if _, err := a.Translate(t.Context(), req("x")); providers.Classify(err) != want {
			t.Errorf("%s: %v", code, err)
		}
	}
	long, _ := newAdapter(t, failWith("ValidationException", "Input is too long for requested model"), nil)
	if _, err := long.Translate(t.Context(), req("x")); !errors.Is(err, providers.ErrTooLarge) {
		t.Fatal(err)
	}
}

func TestErrorsLeakNothing(t *testing.T) {
	const text = "private customer sentence"
	for _, h := range []handler{
		failWith("ValidationException", text+" "+fixtureSecret+" too long"),
		failWith("Bad Code "+fixtureSecret, text),
		func(context.Context, *bedrockruntime.ConverseInput) (*bedrockruntime.ConverseOutput, error) {
			return nil, errors.New("dial 10.0.0.1 " + text + fixtureSecret)
		},
		fixed(text + " " + fixtureSecret),
	} {
		a, _ := newAdapter(t, h, nil)
		_, err := a.Translate(t.Context(), req(text))
		if err == nil || strings.Contains(err.Error(), text) || strings.Contains(err.Error(), fixtureSecret) {
			t.Fatalf("%v", err)
		}
	}
}

func TestOutputIsPerSegmentNotShared(t *testing.T) {
	a, _ := newAdapter(t, fixed(`{"items":[{"i":0,"t":"a"}]}`), nil)
	in := req("x")
	res, err := a.Translate(t.Context(), in)
	if err != nil || in.Segments[0] != "x" || res.Segments[0] != "a" {
		t.Fatal("the request slice must not be modified")
	}
}
