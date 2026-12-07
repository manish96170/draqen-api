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

// NewSpillResolver returns the events.PayloadResolver that reads a payload Emit spilled to the object store (key _system/outbox/<ws>/...).
// It is nil without a store: the dispatcher then refuses and retries the delivery of a spilled event instead of handing a consumer the
// placeholder. The reference comes from the stored envelope, but it is still checked against the prefix of the delivery's workspace, so a
// forged or crossed reference cannot read another tenant's object. That, a missing object, an object above events.MaxSpillBytes (the bound Emit
// enforces) and one that is not valid JSON are permanent (events.ErrPayloadGone and the errors wrapping it).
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
		b, err := io.ReadAll(io.LimitReader(rc, events.MaxSpillBytes+1))
		switch {
		case err != nil:
			return nil, err
		case len(b) > events.MaxSpillBytes:
			return nil, events.ErrPayloadTooLarge
		case !json.Valid(b):
			return nil, events.ErrPayloadCorrupt
		}
		return b, nil
	}
}
