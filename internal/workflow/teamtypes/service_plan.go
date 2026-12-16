package teamtypes

import (
	"context"
	"strconv"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

func itoa(i int) string { return strconv.Itoa(i) }

// change is one row to write: New inserts, otherwise it updates. Rebind is set when the workflow differs and issues need the job.
type change struct {
	Row     Row
	Old     *Row
	Rebind  *rebind.Payload
	Enabled bool
}

type plan struct {
	changes []change
	// off are the rows that are not listed any more and get disabled.
	off []Row
}

// plan compares the input with the stored rows and decides, per row, whether the binding is written now or a rebind job is needed. It
// refuses a changed binding while a rebind of the row runs (RULE-29) and a workflow change whose issues lack a complete mapping.
func (s *Service) plan(ctx context.Context, q db.Querier, ws, team uuid.UUID, in Input) (plan, error) {
	rows, err := s.d.Store.Rows(ctx, q, ws, team)
	if err != nil {
		return plan{}, err
	}
	old := map[uuid.UUID]*Row{}
	for i := range rows {
		old[rows[i].IssueTypeID] = &rows[i]
	}
	var p plan
	rebinds := 0
	listed := map[uuid.UUID]bool{}
	for i, it := range in.Items {
		listed[it.IssueTypeID] = true
		c := change{Old: old[it.IssueTypeID], Row: Row{IssueTypeID: it.IssueTypeID, WorkflowID: it.WorkflowID, Enabled: it.Enabled,
			Position: it.Position, DefaultTemplateID: it.DefaultTemplateID, SLAPolicyID: it.SLAPolicyID}}
		if c.Old != nil && sameRow(*c.Old, c.Row) {
			continue
		}
		if c.Old != nil {
			if err = s.checkRebind(ctx, q, ws, team, i, it, &c, &rebinds); err != nil {
				return plan{}, err
			}
		}
		p.changes = append(p.changes, c)
	}
	for _, r := range rows {
		if !listed[r.IssueTypeID] && r.Enabled {
			p.off = append(p.off, r)
		}
	}
	return p, nil
}

func sameRow(a, b Row) bool {
	return a.WorkflowID == b.WorkflowID && a.Enabled == b.Enabled && a.Position == b.Position &&
		eq(a.DefaultTemplateID, b.DefaultTemplateID) && eq(a.SLAPolicyID, b.SLAPolicyID)
}

func eq(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
