package queue

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ids"
)

// sqsBody is the SQS message body: everything of the Message except the queue name (which is the queue URL). The logical group and
// dedupe keys travel in the body so a standard queue (no group or dedupe attribute) round-trips them too. v is the body version.
type sqsBody struct {
	V           int             `json:"v"`
	ID          uuid.UUID       `json:"id"`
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

// logicalID is the id a handler sees as Delivery.ID (jobs.Runner parses it as a uuid). Message has no id field, so the adapter assigns
// it at publish: derived from (workspace, queue, dedupe key) when there is a dedupe key (a republish keeps the id), random otherwise.
func logicalID(m Message) uuid.UUID {
	if m.DedupeKey == "" {
		return ids.New()
	}
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("draqen:sqs:"+m.WorkspaceID.String()+"|"+m.Queue+"|"+m.DedupeKey))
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
	b, err := json.Marshal(sqsBody{V: 1, ID: logicalID(m), Kind: m.Kind, WorkspaceID: m.WorkspaceID, Payload: m.Payload,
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

// DecodeSQSBody rebuilds the Message and the logical id of an SQS body for queueName. Group and dedupe keys come from the body, never
// from the SQS attributes (those are the scoped ids). An unknown version, a missing kind or id is ErrBadMessage: a retry cannot fix it.
func DecodeSQSBody(queueName, body string) (Message, uuid.UUID, error) {
	var b sqsBody
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		return Message{}, uuid.Nil, fmt.Errorf("%w: body is not valid", ErrBadMessage)
	}
	if b.V != 1 || b.Kind == "" || b.ID == uuid.Nil || len(b.Payload) > MaxPayload {
		return Message{}, uuid.Nil, fmt.Errorf("%w: unsupported body", ErrBadMessage)
	}
	return Message{Queue: queueName, Kind: b.Kind, WorkspaceID: b.WorkspaceID, Payload: b.Payload, GroupKey: b.GroupKey,
		DedupeKey: b.DedupeKey, Meta: Trace(b.Meta)}, b.ID, nil
}
