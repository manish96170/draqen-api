package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
)

// PointerVersion is the version of the body of an SQS job message: {"v":1,"job_id":"<uuid>"} is the Message.Payload the tick-jobs republisher sends, and
// the whole of it. The queue never holds a job payload: the system role cannot read one, and the runner resolves the id through the claim function.
const PointerVersion = 1

const maxPointer = 256

// ErrBadPointer: the payload of a job message is not a pointer. A retry cannot fix it, so DecodePointer's callers mark it Permanent.
var ErrBadPointer = fmt.Errorf("%w: a job message must carry {\"v\":1,\"job_id\":uuid} and nothing else", ErrBadMessage)

type pointerBody struct {
	V     int    `json:"v"`
	JobID string `json:"job_id"`
}

// DecodePointer reads the job id of a pointer payload. Unknown fields, another version, a missing or nil id and anything larger than a pointer are
// refused, so a message that carries a job payload is never run.
func DecodePointer(payload []byte) (uuid.UUID, error) {
	if len(payload) == 0 || len(payload) > maxPointer {
		return uuid.Nil, ErrBadPointer
	}
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	var b pointerBody
	if err := dec.Decode(&b); err != nil || b.V != PointerVersion || dec.More() {
		return uuid.Nil, ErrBadPointer
	}
	id, err := uuid.Parse(b.JobID)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, ErrBadPointer
	}
	return id, nil
}

// ByIDRunner claims a job by id and runs a handler on it: *PG.
type ByIDRunner interface {
	RunByID(ctx context.Context, id uuid.UUID, h Handler) error
}

// PointerHandler turns the pointer of a delivery into the job it names. The workspace, kind and payload of the message are never used: they come
// from the claimed row. A message that is not a pointer is a permanent failure and runs nothing.
func PointerHandler(r ByIDRunner, h Handler) Handler {
	return func(ctx context.Context, d Delivery) error {
		id, err := DecodePointer(d.Payload)
		if err != nil {
			return Permanent(err)
		}
		return r.RunByID(ctx, id, h)
	}
}
