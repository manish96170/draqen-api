package bedrock

import (
	"bytes"
	"encoding/json"

	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

// parseReply returns the n translations in request order. The reply must be exactly one JSON object
// {"items":[{"i":..,"t":..}]} with each index 0..n-1 once; anything else is a transient bad response. A reply cut
// off by the token limit or stopped by a content filter is classified before parsing.
func parseReply(out *bedrockruntime.ConverseOutput, n int) ([]string, error) {
	if out == nil {
		return nil, &Error{Class: errBadResponse}
	}
	switch out.StopReason {
	case types.StopReasonMaxTokens:
		return nil, &Error{Class: errBadResponse}
	case types.StopReasonContentFiltered, types.StopReasonGuardrailIntervened:
		return nil, &Error{Class: providers.ErrUnsupported}
	}
	msg, ok := out.Output.(*types.ConverseOutputMemberMessage)
	if !ok || len(msg.Value.Content) != 1 {
		return nil, &Error{Class: errBadResponse}
	}
	block, ok := msg.Value.Content[0].(*types.ContentBlockMemberText)
	if !ok {
		return nil, &Error{Class: errBadResponse}
	}
	var body struct {
		Items []item `json:"items"`
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(block.Value)))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || dec.More() || len(body.Items) != n {
		return nil, &Error{Class: errBadResponse}
	}
	texts := make([]string, n)
	seen := make([]bool, n)
	for _, it := range body.Items {
		if it.I < 0 || it.I >= n || seen[it.I] {
			return nil, &Error{Class: errBadResponse}
		}
		seen[it.I], texts[it.I] = true, it.T
	}
	return texts, nil
}
