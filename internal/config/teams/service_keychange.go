package teams

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// keyChange decides a requested key change under the row lock FOR UPDATE the caller holds; it returns the new key, or nil when the key stays.
// Refused, not settled (QB-4): a key that is any team's key or alias (an own retired key and an old key of another team included), and a reserved row of a
// purged team. The pre-check cannot see a row hidden by RLS; the unique index and the triggers then refuse the write with the same ErrKeyTaken.
func (s *Service) keyChange(ctx context.Context, tx db.Tx, a reqctx.Actor, cur Team, in UpdateInput) (*string, error) {
	if in.Key == nil {
		return nil, nil
	}
	k, err := NormalizeKey(*in.Key)
	if err != nil {
		return nil, err
	}
	if k == cur.Key {
		return nil, nil
	}
	if err := s.gate.Require(ctx, a, atomTeamKeyChange, authz.Scope{TeamID: cur.ID}, false); err != nil {
		return nil, err
	}
	if cur.KeyLockedAt != nil && !in.ConfirmKeyChange {
		return nil, &ConfirmationError{Impact: s.impact(ctx, tx, cur, k)}
	}
	if known, err := s.store.KeyKnown(ctx, tx, a.WorkspaceID, k); err != nil || known {
		if err == nil {
			err = ErrKeyTaken
		}
		return nil, err
	}
	n, err := s.store.AliasCount(ctx, tx, a.WorkspaceID, cur.ID)
	if err != nil {
		return nil, err
	}
	if n >= MaxAliases {
		return nil, ErrAliasLimit
	}
	return &k, nil
}

// impact is the KeyImpact of the change; a count that cannot be read is reported as 0 rather than failing the confirmation answer.
func (s *Service) impact(ctx context.Context, q db.Querier, cur Team, to string) KeyImpact {
	im := KeyImpact{TeamID: cur.ID, FromKey: cur.Key, ToKey: to, Locked: cur.KeyLockedAt != nil}
	if s.counts != nil {
		im.RedirectedIssueCount, _ = s.counts.CountByTeam(ctx, q, cur.WorkspaceID, cur.ID)
	}
	im.AliasCount, _ = s.store.AliasCount(ctx, q, cur.WorkspaceID, cur.ID)
	return im
}
