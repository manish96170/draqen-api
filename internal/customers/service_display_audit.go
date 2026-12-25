package customers

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const evDisplayAudit = "customer.display_settings"

// finishDisplay writes the audit row (security level, before and after of the touched keys: ids, enums and booleans only) and stages the workspace or team
// event when an emitter is wired (QD-7). The audit id derives from the scope and the settings version (strictly increasing), so a retried transaction writes it once and two equal changes never collide.
func (s *Service) finishDisplay(ctx context.Context, tx db.Tx, ws uuid.UUID, ch DisplayChange, version int) error {
	target, ttype := ws, "workspace"
	meta := map[string]any{"category": "security", "scope": ch.Scope}
	if ch.TeamID != nil {
		target, ttype = *ch.TeamID, "team"
		meta["team_id"] = ch.TeamID.String()
	}
	before, _ := json.Marshal(ch.Before)
	after, _ := json.Marshal(ch.After)
	id := audit.IdempotencyID(ws, "", evDisplayAudit+":"+ch.Scope+":"+itoa(version), target)
	write := s.auditWrite
	if write == nil {
		write = func(ctx context.Context, q db.Querier, e audit.Entry) error {
			_, err := audit.WritePayload(ctx, q, e)
			return err
		}
	}
	if err := write(ctx, tx, audit.Entry{ID: id, Action: evDisplayAudit, Level: "security", Outcome: "success", TargetType: ttype,
		TargetID: target, Meta: meta, Before: before, After: after}); err != nil {
		return err
	}
	if s.opt.DisplayEvents == nil {
		return nil
	}
	return s.opt.DisplayEvents(ctx, tx, ch)
}
