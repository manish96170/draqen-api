package queue

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// sqsBody is the SQS message body: everything of the Message except the queue name (which is the queue URL). The logical group and
// dedupe keys travel in the body so a standard queue (no group or dedupe attribute) round-trips them too. v is the body version.
type sqsBody struct {
	V           int             `json:"v"`
	Kind        string          `json:"kind"`
	WorkspaceID uuid.UUID       `json:"workspace_id"`
	Payload     json.RawMessage `json:"payload,omitempty"`
	GroupKey    string          `json:"group_key,omitempty"`
	DedupeKey   string          `json:"dedupe_key,omitempty"`
	Meta        sqsMeta         `json:"meta"`
}

type sqsMeta struct {
	RequestID   string    `json:"request_id,omitempty"`
	ChainID     uuid.UUID `json:"chain_id"`
	ChainDepth  int       `json:"chain_depth"`
	Traceparent string    `json:"traceparent,omitempty"`
	RequestedBy uuid.UUID `json:"requested_by"`
}

var sqsIDChars = regexp.MustCompile("^[A-Za-z0-9!\"#$%&'()*+,./:;<=>?@\\[\\\\\\]^_`{|}~-]+$")

// scopedID is the FIFO group or dedupe id: the workspace id plus the logical key, so equal keys of two workspaces never collide. A value
// beyond SQS's 128 characters or alphabet is replaced by a hash of the same scoped string.
func scopedID(ws uuid.UUID, key string) string {
	s := ws.String() + ":" + key
	if len(s) <= 128 && sqsIDChars.MatchString(s) {
		return s
	}
	h := sha256.Sum256([]byte(s))
	return "h:" + hex.EncodeToString(h[:])
}

func isFIFO(url string) bool { return strings.HasSuffix(url, ".fifo") }

func (s *SQS) entry(m Message) (BatchEntry, error) {
	url := s.urls[m.Queue]
	switch {
	case m.Queue == "" || m.Kind == "":
		return BatchEntry{}, fmt.Errorf("%w: queue and kind are required", ErrBadMessage)
	case url == "":
		return BatchEntry{}, fmt.Errorf("%w: no URL for queue %q", ErrBadMessage, m.Queue)
	case len(m.Payload) > MaxPayload:
		return BatchEntry{}, fmt.Errorf("%w: payload above %d bytes", ErrBadMessage, MaxPayload)
	case m.Delay < 0 || m.Delay > MaxSQSDelay || m.Meta.ChainDepth < 0:
		return BatchEntry{}, fmt.Errorf("%w: delay outside 0..15 min or negative chain depth", ErrBadMessage)
	case len(m.Payload) > 0 && !json.Valid(m.Payload):
		return BatchEntry{}, fmt.Errorf("%w: payload is not JSON", ErrBadMessage)
	case isFIFO(url) && (m.GroupKey == "" || m.DedupeKey == ""):
		return BatchEntry{}, fmt.Errorf("%w: a FIFO queue needs a group key and a dedupe key", ErrBadMessage)
	case isFIFO(url) && m.Delay > 0:
		return BatchEntry{}, fmt.Errorf("%w: a FIFO queue has no per-message delay", ErrBadMessage)
	}
	b, err := json.Marshal(sqsBody{V: 1, Kind: m.Kind, WorkspaceID: m.WorkspaceID, Payload: m.Payload,
		GroupKey: m.GroupKey, DedupeKey: m.DedupeKey, Meta: sqsMeta(m.Meta)})
	if err != nil {
		return BatchEntry{}, fmt.Errorf("%w: %w", ErrBadMessage, err)
	}
	e := BatchEntry{Body: string(b), Delay: m.Delay}
	if isFIFO(url) {
		e.GroupID, e.DedupeID = scopedID(m.WorkspaceID, m.GroupKey), scopedID(m.WorkspaceID, m.DedupeKey)
	}
	return e, nil
}

// DecodeSQSBody rebuilds the Message of an SQS body for queueName. Group and dedupe keys come from the body, never from the SQS
// attributes (those are the scoped ids). An unknown version or a missing kind is ErrBadMessage: a retry cannot fix it.
//
// OPEN (contract gap): Message has no id field, so the body carries no job id and the adapter cannot give a handler the id of a jobs
// row; jobs.Runner needs it (jobs.Enqueue would have to pass it). On a standard queue DedupeKey is carried but not enforced by SQS:
// deliveries are at least once and handlers must be idempotent.
func DecodeSQSBody(queueName, body string) (Message, error) {
	var b sqsBody
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		return Message{}, fmt.Errorf("%w: body is not valid", ErrBadMessage)
	}
	if b.V != 1 || b.Kind == "" || len(b.Payload) > MaxPayload {
		return Message{}, fmt.Errorf("%w: unsupported body", ErrBadMessage)
	}
	return Message{Queue: queueName, Kind: b.Kind, WorkspaceID: b.WorkspaceID, Payload: b.Payload, GroupKey: b.GroupKey,
		DedupeKey: b.DedupeKey, Meta: Trace(b.Meta)}, nil
}
