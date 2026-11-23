package aiprov

import (
	"context"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

// KnownCaps is the closed capability list of this port: portability.md 3.10 defines none (owner question: JSON mode support).
func KnownCaps() []ports.Cap { return nil }

// Limits enforced by every implementation (spec gap: the numbers are assumptions, owner question).
const (
	MaxModelBytes      = 256
	MaxMessages        = 256
	MaxCompleteTokens  = 1 << 20
	MaxEmbedInputs     = 2048
	MaxEmbedInputBytes = 32 << 10
)

// Role is the author of a message. Closed list, see Roles.
type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// Roles returns the closed role list in a stable order.
func Roles() []Role { return []Role{RoleSystem, RoleUser, RoleAssistant} }

// Message is one turn. Content is non-empty.
type Message struct {
	Role    Role
	Content string
}

// CompleteReq is a completion request (spec names the type only; fields follow "JSON mode, max tokens"). Model and a non-empty Messages
// list are required, MaxTokens is 1 to MaxCompleteTokens (no unbounded generation), and the last message is from the user.
type CompleteReq struct {
	Model     string
	Messages  []Message
	JSON      bool
	MaxTokens int
}

// FinishReason says why generation ended. Closed list: FinishStop, FinishLength.
type FinishReason string

const (
	FinishStop   FinishReason = "stop"
	FinishLength FinishReason = "length"
)

// CompleteResp is the result. With CompleteReq.JSON the Text is one valid JSON document unless FinishReason is length.
type CompleteResp struct {
	Text         string
	FinishReason FinishReason
	InputTokens  int
	OutputTokens int
}

// Provider is the AI port (portability.md 3.10). Errors are *ports.Error; KindUnavailable and KindTimeout are retryable (Kind.Transient),
// KindLimit is a provider rate limit or oversize input, KindInvalid never retried.
type Provider interface {
	ports.Adapter
	// Complete runs one completion.
	Complete(ctx context.Context, r CompleteReq) (CompleteResp, error)
	// Embed returns one vector per input, in order. The dimension is stable for a model: every vector has the same length across calls.
	// 1 to MaxEmbedInputs inputs, each non-empty and at most MaxEmbedInputBytes.
	Embed(ctx context.Context, model string, inputs []string) ([][]float32, error)
}

func bad(op, detail string) error { return ports.Invalid("aiprov", op, detail) }

func validModel(m string) bool {
	return m != "" && len(m) <= MaxModelBytes && !strings.ContainsAny(m, "\r\n\x00")
}

// ValidateComplete applies the CompleteReq rules.
func ValidateComplete(r CompleteReq) error {
	if !validModel(r.Model) || len(r.Messages) == 0 || len(r.Messages) > MaxMessages || r.MaxTokens < 1 || r.MaxTokens > MaxCompleteTokens {
		return bad("Complete", "model, messages or max tokens out of range")
	}
	for _, m := range r.Messages {
		if m.Content == "" || (m.Role != RoleSystem && m.Role != RoleUser && m.Role != RoleAssistant) {
			return bad("Complete", "empty content or unknown role")
		}
	}
	if r.Messages[len(r.Messages)-1].Role != RoleUser {
		return bad("Complete", "last message must be from the user")
	}
	return nil
}

// ValidateEmbed applies the Embed rules.
func ValidateEmbed(model string, inputs []string) error {
	if !validModel(model) || len(inputs) == 0 || len(inputs) > MaxEmbedInputs {
		return bad("Embed", "model or input count out of range")
	}
	for _, in := range inputs {
		if in == "" || len(in) > MaxEmbedInputBytes {
			return bad("Embed", "empty or oversize input")
		}
	}
	return nil
}
