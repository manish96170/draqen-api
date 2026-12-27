// kb:authoring

package scopes

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Apply makes the stored scopes of a target equal to want (normalised) by a diff: missing entries are inserted with a new id from newID,
// extra rows are deleted, unchanged rows keep their id and created_at. It returns how many were added and removed; (0, 0) means no write.
// The caller holds the target lock and has validated the new ids (ValidateRefs); the trigger guard_scope_refs is the backstop.
func Apply(ctx context.Context, q db.Querier, ws uuid.UUID, tt kb.TargetType, target uuid.UUID, want []Ref, newID func() uuid.UUID) (added, removed int, err error) {
	existing, err := List(ctx, q, ws, tt, target)
	if err != nil {
		return 0, 0, err
	}
	keep := make(map[Ref]bool, len(want))
	for _, s := range want {
		keep[s] = true
	}
	have := make(map[Ref]bool, len(existing))
	var drop []uuid.UUID
	for _, s := range existing {
		r := Ref{s.ScopeType, s.ScopeID}
		have[r] = true
		if !keep[r] {
			drop = append(drop, s.ID)
		}
	}
	if len(drop) > 0 {
		if _, err := q.Exec(ctx, sqlScopeDelete, ws, drop); err != nil {
			return 0, 0, err
		}
	}
	for _, s := range want {
		if have[s] {
			continue
		}
		if _, err := q.Exec(ctx, sqlScopeInsert, newID(), ws, string(tt), target, string(s.Type), s.ID); err != nil {
			return 0, 0, err
		}
		added++
	}
	return added, len(drop), nil
}
