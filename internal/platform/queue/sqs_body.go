package queue

import (
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
)

// sqsBody is the SQS message body: the whole Message except its routing fields, which travel as SQS attributes (queue name by URL,
// group and dedupe ids). v is the body version.
type sqsBody struct {
	V           int             `json:"v"`
	Kind        string          `json:"kind"`
	WorkspaceID uuid.UUID       `json:"workspace_id"`
	Payload     json.RawMessage `json:"payload,omitempty"`
	Meta        sqsMeta         `json:"meta"`
}

type sqsMeta struct {
	RequestID   string    `json:"request_id,omitempty"`
	ChainID     uuid.UUID `json:"chain_id"`
	ChainDepth  int       `json:"chain_depth"`
	Traceparent string    `json:"traceparent,omitempty"`
	RequestedBy uuid.UUID `json:"requested_by"`
}

func (s *SQS) entry(m Message) (BatchEntry, error) {
	switch {
	case m.Queue == "" || m.Kind == "":
		return BatchEntry{}, fmt.Errorf("%w: queue and kind are required", ErrBadMessage)
	case s.urls[m.Queue] == "":
		return BatchEntry{}, fmt.Errorf("%w: no URL for queue %q", ErrBadMessage, m.Queue)
	case len(m.Payload) > MaxPayload:
		return BatchEntry{}, fmt.Errorf("%w: payload above %d bytes", ErrBadMessage, MaxPayload)
	case m.Delay < 0 || m.Delay > MaxSQSDelay || m.Meta.ChainDepth < 0:
		return BatchEntry{}, fmt.Errorf("%w: delay outside 0..15 min or negative chain depth", ErrBadMessage)
	case len(m.Payload) > 0 && !json.Valid(m.Payload):
		return BatchEntry{}, fmt.Errorf("%w: payload is not JSON", ErrBadMessage)
	}
	b, err := json.Marshal(sqsBody{V: 1, Kind: m.Kind, WorkspaceID: m.WorkspaceID, Payload: m.Payload, Meta: sqsMeta(m.Meta)})
	if err != nil {
		return BatchEntry{}, fmt.Errorf("%w: %w", ErrBadMessage, err)
	}
	return BatchEntry{Body: string(b), GroupID: m.GroupKey, DedupeID: m.DedupeKey, Delay: m.Delay}, nil
}

// DecodeSQSBody rebuilds the Message of an SQS body for queueName; group and dedupe ids come from the SQS message attributes. An
// unknown version or a missing kind is ErrBadMessage (the caller records it as dead: a retry cannot fix it).
func DecodeSQSBody(queueName, body, groupID, dedupeID string) (Message, error) {
	var b sqsBody
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		return Message{}, fmt.Errorf("%w: body is not valid", ErrBadMessage)
	}
	if b.V != 1 || b.Kind == "" || len(b.Payload) > MaxPayload {
		return Message{}, fmt.Errorf("%w: unsupported body", ErrBadMessage)
	}
	return Message{Queue: queueName, Kind: b.Kind, WorkspaceID: b.WorkspaceID, Payload: b.Payload, GroupKey: groupID,
		DedupeKey: dedupeID, Meta: Trace(b.Meta)}, nil
}
