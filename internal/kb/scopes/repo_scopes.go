// kb:authoring

package scopes

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// List returns the scope rows of a target ordered by (type, id).
func List(ctx context.Context, q db.Querier, ws uuid.UUID, tt kb.TargetType, target uuid.UUID) ([]kb.Scope, error) {
	rows, err := q.Query(ctx, sqlScopeListRows, ws, string(tt), target)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []kb.Scope
	for rows.Next() {
		s := kb.Scope{TargetType: tt, TargetID: target}
		if err := rows.Scan(&s.ID, &s.ScopeType, &s.ScopeID); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ValidateRefs checks that every entry of want that is not in existing is usable: a live customer (not deleted, not merged away) or a
// non-archived tier of the workspace. Entries already stored (existing) are not checked, so a list that still holds an archived tier can be
// saved again. The first bad entry is ScopeUnknown with its index in want, whatever the reason; one batched query per type.
func ValidateRefs(ctx context.Context, q db.Querier, ws uuid.UUID, want []Ref, existing []kb.Scope) *apperr.Error {
	have := map[Ref]bool{}
	for _, s := range existing {
		have[Ref{s.ScopeType, s.ScopeID}] = true
	}
	ids := map[kb.ScopeType][]uuid.UUID{}
	for _, s := range want {
		if !have[s] {
			ids[s.Type] = append(ids[s.Type], s.ID)
		}
	}
	live := map[Ref]bool{}
	for _, typ := range []kb.ScopeType{kb.ScopeCustomer, kb.ScopeTier} {
		if len(ids[typ]) == 0 {
			continue
		}
		rows, err := queryLive(ctx, q, typ, ws, ids[typ])
		if err != nil {
			return apperr.Wrap(err)
		}
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return apperr.Wrap(err)
			}
			live[Ref{typ, id}] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return apperr.Wrap(err)
		}
	}
	for i, s := range want {
		if !have[s] && !live[s] {
			return kb.ScopeUnknown(i)
		}
	}
	return nil
}

func queryLive(ctx context.Context, q db.Querier, typ kb.ScopeType, ws uuid.UUID, ids []uuid.UUID) (pgx.Rows, error) {
	if typ == kb.ScopeCustomer {
		return q.Query(ctx, sqlScopeLiveCust, ws, ids)
	}
	return q.Query(ctx, sqlScopeLiveTier, ws, ids)
}
