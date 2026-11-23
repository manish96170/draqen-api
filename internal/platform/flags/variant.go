package flags

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// eval picks the effective row (workspace over instance) and applies the rollout to the subject (workspace, else user).
func (e *Engine) eval(ctx context.Context, key string) (f Flag, on bool, err error) {
	a, _ := reqctx.ActorFrom(ctx)
	rows, err := e.rows(ctx, a.WorkspaceID)
	if err != nil {
		return Flag{}, false, err
	}
	cands := rows[key]
	for _, want := range []uuid.UUID{a.WorkspaceID, uuid.Nil} {
		var hit []Flag
		for _, c := range cands {
			if c.Workspace == want {
				hit = append(hit, c)
			}
		}
		if len(hit) > 1 {
			return Flag{}, false, nil // duplicate rows violate the unique key: fail closed
		}
		if len(hit) == 1 {
			return hit[0], hit[0].Enabled && inRollout(key, hit[0].Rollout, subject(a)), nil
		}
		if want == uuid.Nil {
			break
		}
	}
	return Flag{}, false, nil
}

func subject(a reqctx.Actor) uuid.UUID {
	if a.WorkspaceID != uuid.Nil {
		return a.WorkspaceID
	}
	return a.UserID
}

func inRollout(key string, pct int, subj uuid.UUID) bool {
	switch {
	case pct >= 100:
		return pct == 100
	case pct <= 0 || subj == uuid.Nil:
		return false
	}
	return Bucket(key, subj) < pct
}

// Variant decodes the payload of an enabled flag into v. found is false for an unknown or disabled flag.
func (e *Engine) Variant(ctx context.Context, key string, v any) (bool, error) {
	if v == nil {
		return false, errors.New("flags: Variant needs a destination")
	}
	f, on, err := e.eval(ctx, key)
	if err != nil {
		return false, fmt.Errorf("flags: load: %w", err)
	}
	if !on {
		return false, nil
	}
	if len(f.Payload) == 0 {
		return true, nil
	}
	if err := json.Unmarshal(f.Payload, v); err != nil {
		return true, fmt.Errorf("flags: payload of %q: %w", key, err)
	}
	return true, nil
}
