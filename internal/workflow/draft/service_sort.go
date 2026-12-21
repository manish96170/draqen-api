package draft

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/fracindex"
)

// keyAfter returns a sort key placing a new item after the item with key prev ("" = first position) and before next ("" = last).
func keyAfter(prev, next string) (string, error) {
	k, err := fracindex.TryBetween(prev, next)
	if errors.Is(err, fracindex.ErrTooLong) {
		return "", err
	}
	if err != nil {
		return "", opErr(CodeArgsInvalid, "/args", "%v", err)
	}
	return k, nil
}

// statusSlot computes the key for status placement after `after` (nil = first), ignoring the status `skip` itself.
// When the key space between two neighbours is exhausted the server rebalances the keys of all statuses and logs it; the user sees nothing
// (sort_key exhaustion is not a public code, lane C DECISIONS B11).
func (d *Doc) statusSlot(after *uuid.UUID, skip uuid.UUID, atEndIfNil bool) (string, error) {
	k, err := d.statusSlotOnce(after, skip, atEndIfNil)
	if !errors.Is(err, fracindex.ErrTooLong) {
		return k, err
	}
	if rerr := d.rebalanceStatuses(); rerr != nil {
		return "", rerr
	}
	return d.statusSlotOnce(after, skip, atEndIfNil)
}

func (d *Doc) rebalanceStatuses() error {
	keys, err := fracindex.TryBetweenN("", "", len(d.Statuses))
	if err != nil {
		return fmt.Errorf("draft: rebalancing %d status sort keys: %w", len(d.Statuses), err)
	}
	for i := range d.Statuses {
		d.Statuses[i].SortKey = keys[i]
	}
	slog.Warn("workflow draft: status sort keys exhausted, rebalanced", "statuses", len(d.Statuses))
	return nil
}

func (d *Doc) statusSlotOnce(after *uuid.UUID, skip uuid.UUID, atEndIfNil bool) (string, error) {
	var prev, next string
	if after == nil && atEndIfNil {
		for _, s := range d.Statuses {
			if s.ID != skip {
				prev = s.SortKey
			}
		}
		return keyAfter(prev, "")
	}
	found := after == nil
	for _, s := range d.Statuses {
		if s.ID == skip {
			continue
		}
		if found {
			next = s.SortKey
			break
		}
		if s.ID == *after {
			found, prev = true, s.SortKey
		}
	}
	if !found {
		return "", opErr(CodeStatusNotFound, "/args/after_status_id", "status %s is not in the draft", after)
	}
	return keyAfter(prev, next)
}

func (d *Doc) lastTransitionKey() string {
	last := ""
	for _, t := range d.Transitions {
		if t.SortKey > last {
			last = t.SortKey
		}
	}
	return last
}
