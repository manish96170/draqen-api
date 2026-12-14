package fieldcfg

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Requirements adapts Service to gates.FieldRequirements (F06 RULE-21). It maps a gates.Change to a RequirementInput: the status category of the
// target comes from Status, StatusChanged is true on create or when From differs from To, and Before is not available (see Service.Missing).
type Requirements struct {
	Service *Service
}

var (
	_ gates.FieldRequirements = Requirements{}
	_ gates.FieldValues       = Values{}
)

// Missing implements gates.FieldRequirements.
func (r Requirements) Missing(ctx context.Context, q db.Querier, ch *gates.Change) ([]gates.Missing, error) {
	cat := ""
	if r.Service.Status != nil {
		c, err := r.Service.Status.Category(ctx, q, ch.Workspace, ch.To)
		if err != nil {
			return nil, err
		}
		cat = c
	}
	typ := &ch.IssueTypeID
	if ch.IssueTypeID == uuid.Nil {
		typ = nil
	}
	return r.Service.Missing(ctx, q, RequirementInput{
		Workspace: ch.Workspace, TeamID: ch.TeamID, IssueTypeID: typ, Create: ch.Create,
		StatusChanged: ch.Create || ch.From == nil || *ch.From != ch.To, StatusID: ch.To, StatusCategory: cat, Before: ch.Before, Changed: ch.Changed, After: ch.After,
	})
}
