package events

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

const maxSpilledBytes = 64 << 20

// StorePayloadResolver resolves a spilled payload from the object store. The reference must lie under the workspace's own spill prefix (the one
// Unit.spill writes), so a forged or foreign reference is permanent and no other tenant's object is ever read; an absent object is ErrPayloadGone.
func StorePayloadResolver(s objectstore.Store) PayloadResolver {
	return func(ctx context.Context, ws uuid.UUID, ref string) (json.RawMessage, error) {
		if ws == uuid.Nil || !strings.HasPrefix(ref, fmt.Sprintf("_system/outbox/%s/", ws)) || strings.Contains(ref, "..") {
			return nil, permanent("spilled payload reference is outside the workspace")
		}
		r, _, err := s.Get(ctx, objectstore.Files, ref, objectstore.GetOpts{})
		if ports.KindOf(err) == ports.KindNotFound {
			return nil, ErrPayloadGone
		}
		if err != nil {
			return nil, err
		}
		defer func() { _ = r.Close() }()
		b, err := io.ReadAll(io.LimitReader(r, maxSpilledBytes+1))
		if err != nil || len(b) > maxSpilledBytes || !json.Valid(b) {
			return nil, fmt.Errorf("events: spilled payload unreadable")
		}
		return b, nil
	}
}
