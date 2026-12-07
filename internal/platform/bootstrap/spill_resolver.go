package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// maxSpilled bounds what the resolver reads into memory; a larger object is not something Emit wrote.
const maxSpilled = 32 << 20

// NewSpillResolver returns the events.PayloadResolver that reads a payload Emit spilled to the object store (key _system/outbox/<ws>/...).
// It is nil without a store: the dispatcher then refuses and retries the delivery of a spilled event instead of handing a consumer the
// placeholder. The reference comes from the stored envelope, but it is still checked against the prefix of the delivery's workspace, so a
// forged or crossed reference cannot read another tenant's object; that and a missing object are permanent (events.ErrPayloadGone).
func NewSpillResolver(store objectstore.Store) events.PayloadResolver {
	if store == nil {
		return nil
	}
	return func(ctx context.Context, ws uuid.UUID, ref string) (json.RawMessage, error) {
		if ws == uuid.Nil || !strings.HasPrefix(ref, events.SpillPrefix(ws)) {
			return nil, fmt.Errorf("%w: reference outside the workspace prefix", events.ErrPayloadGone)
		}
		rc, _, err := store.Get(ctx, objectstore.Files, ref, objectstore.GetOpts{})
		switch {
		case errors.Is(err, ports.ErrNotFound), errors.Is(err, ports.ErrInvalid):
			return nil, fmt.Errorf("%w: %w", events.ErrPayloadGone, err)
		case err != nil:
			return nil, err
		}
		defer func() { _ = rc.Close() }()
		b, err := io.ReadAll(io.LimitReader(rc, maxSpilled+1))
		if err != nil {
			return nil, err
		}
		if len(b) > maxSpilled {
			return nil, errors.New("bootstrap: spilled payload above the read limit")
		}
		return b, nil
	}
}
