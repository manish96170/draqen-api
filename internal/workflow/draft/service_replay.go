package draft

import (
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
)

// replayNamespace is the fixed UUIDv5 namespace of replay-derived ids.
func replayNamespace() uuid.UUID { return uuid.MustParse("6f0c4f04-0b6e-5c1e-9a3d-2f06a4d1c0de") }

// replayID derives the id of an object created by a no-id op: UUIDv5 over draft id, index of the op in its batch, op name and the canonical
// (re-marshalled, member-sorted) payload. The same batch replayed against the same draft yields the same id; a different payload or a different
// op index yields a different one, so distinct objects are never merged. Limit: convergence is per identical batch. The same intent sent in a
// different batch layout (other index or payload) creates a second object, so a client that needs cross-batch idempotency must send an id.
func replayID(scope uuid.UUID, index int, op string, payload any) (uuid.UUID, error) {
	raw, _ := json.Marshal(payload)
	c, err := canonicalJSON(raw)
	if err != nil {
		return uuid.Nil, err
	}
	return uuid.NewSHA1(replayNamespace(), []byte(fmt.Sprintf("%s|%d|%s|%s", scope, index, op, c))), nil
}
