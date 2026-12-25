package slaadapter

import (
	"context"
	"fmt"
	"reflect"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

func isNilPtr(v any) bool {
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Interface, reflect.Chan:
		return rv.IsNil()
	}
	return false
}

// ApplyPause writes one toggle through to 05 inside the publish transaction. It is a no-op without the `sla` entitlement and when the stored
// toggle already equals the requested one; any error is returned unchanged in meaning so the publish rolls back and no SLA row is left behind.
func (a *Adapter) ApplyPause(ctx context.Context, tx db.Tx, c publish.PauseChange, source string) error {
	if c.StatusID == uuid.Nil || source == "" || c.AppliesTo != publish.AppliesToResolution || c.ReasonKey == "" {
		return ErrBadChange
	}
	ws, err := workspace(ctx)
	if err != nil {
		return err
	}
	ok, err := a.entitled(ctx, ws)
	if err != nil || !ok {
		return err
	}
	cur, err := a.port.PausedStatuses(ctx, tx, ws, []uuid.UUID{c.StatusID})
	if err != nil {
		return fmt.Errorf("slaadapter: read pause of status %s: %w", c.StatusID, err)
	}
	if cur[c.StatusID] == c.Enabled {
		return nil
	}
	if _, err := a.port.SetStatusPause(ctx, tx, c.StatusID, c.AppliesTo, c.ReasonKey, c.Enabled, source); err != nil {
		return fmt.Errorf("slaadapter: set pause of status %s: %w", c.StatusID, err)
	}
	return nil
}
