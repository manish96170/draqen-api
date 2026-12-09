package bedrock_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
	"github.com/aws/smithy-go"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	br "github.com/manish96170/draqen-api/internal/translation/providers/bedrock"
)

// Fixture secrets are assembled at run time so no secret-like literal sits in the source.
var fixtureSecret = strings.Join([]string{"fixture", "secret", "0000"}, "/")

const model = "fixture.model-v1:0"

type handler func(ctx context.Context, in *bedrockruntime.ConverseInput) (*bedrockruntime.ConverseOutput, error)

// fake records the inputs and answers through the handler. The SDK owns the wire format; the adapter is tested at
// the API seam.
type fake struct {
	h     handler
	mu    sync.Mutex
	calls []*bedrockruntime.ConverseInput
}

func (f *fake) Converse(ctx context.Context, in *bedrockruntime.ConverseInput, _ ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error) {
	f.mu.Lock()
	f.calls = append(f.calls, in)
	f.mu.Unlock()
	return f.h(ctx, in)
}

func (f *fake) seen() []*bedrockruntime.ConverseInput {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*bedrockruntime.ConverseInput(nil), f.calls...)
}

func reply(text string, in, out int32) *bedrockruntime.ConverseOutput {
	return &bedrockruntime.ConverseOutput{
		Output:     &types.ConverseOutputMemberMessage{Value: types.Message{Role: types.ConversationRoleAssistant, Content: []types.ContentBlock{&types.ContentBlockMemberText{Value: text}}}},
		StopReason: types.StopReasonEndTurn,
		Usage:      &types.TokenUsage{InputTokens: aws.Int32(in), OutputTokens: aws.Int32(out)},
	}
}

func fixed(text string) handler {
	return func(context.Context, *bedrockruntime.ConverseInput) (*bedrockruntime.ConverseOutput, error) {
		return reply(text, 100, 50), nil
	}
}

// echo translates every item by prefixing "[DE]".
func echo(_ context.Context, in *bedrockruntime.ConverseInput) (*bedrockruntime.ConverseOutput, error) {
	var req struct {
		Items []struct {
			I int    `json:"i"`
			T string `json:"t"`
		} `json:"items"`
	}
	_ = json.Unmarshal([]byte(userText(in)), &req)
	for k := range req.Items {
		req.Items[k].T = "[DE]" + req.Items[k].T
	}
	b, _ := json.Marshal(req)
	return reply(string(b), 100, 50), nil
}

func userText(in *bedrockruntime.ConverseInput) string {
	return in.Messages[0].Content[0].(*types.ContentBlockMemberText).Value
}

func systemText(in *bedrockruntime.ConverseInput) string {
	return in.System[0].(*types.SystemContentBlockMemberText).Value
}

func failWith(code, msg string) handler {
	return func(context.Context, *bedrockruntime.ConverseInput) (*bedrockruntime.ConverseOutput, error) {
		return nil, &smithy.GenericAPIError{Code: code, Message: msg, Fault: smithy.FaultClient}
	}
}

func newAdapter(t *testing.T, h handler, mut func(*br.Config)) (*br.Adapter, *fake) {
	t.Helper()
	f := &fake{h: h}
	cfg := br.Config{Client: f, ModelID: model}
	if mut != nil {
		mut(&cfg)
	}
	a, err := br.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return a, f
}

func req(segs ...string) providers.Request {
	return providers.Request{Segments: segs, Source: "en", Target: "de", Markup: providers.MarkupPlain}
}
