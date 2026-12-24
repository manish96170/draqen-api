//go:build dbtest

package customers_test

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

func envFor(ws uuid.UUID, typ string, payload any) events.Envelope {
	raw, _ := json.Marshal(payload)
	return events.Envelope{ID: uuid.New(), Type: typ, WorkspaceID: ws, Payload: raw, Entity: events.EntityRef{Type: "issue", ID: uuid.New()}}
}
