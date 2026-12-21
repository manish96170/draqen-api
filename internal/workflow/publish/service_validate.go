package publish

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/validate"
)

// Validate runs the pure validation with facts read inside the transaction. A fact that cannot be read is an error, never an empty answer
// (fail closed). The checks that need rows (an archived workflow, removals without a plan, statuses that cannot be revived) are added here.
func (d *Domain) Validate(ctx context.Context, q db.Querier, ws uuid.UUID, s config.Subject, raw json.RawMessage) (config.Validation, error) {
	next, err := draft.Decode(raw)
	if err != nil {
		return config.Validation{}, errInternal("validate", err)
	}
	live, info, err := d.live(ctx, q, ws, s.ID)
	if err != nil {
		return config.Validation{}, err
	}
	facts, err := d.facts(ctx, q, ws, s.ID, live, next)
	if err != nil {
		return config.Validation{}, err
	}
	run := validate.Run(validate.Input{Live: &live, Draft: next, Facts: facts})
	if run.Fault != nil {
		return config.Validation{}, errInternal("validate", run.Fault)
	}
	res := run.ToConfig()
	extra, err := d.rowChecks(ctx, q, ws, s.ID, info, live, next)
	if err != nil {
		return config.Validation{}, err
	}
	res.Errors = append(res.Errors, extra...)
	res.OK = len(res.Errors) == 0
	return res, nil
}

func (d *Domain) facts(ctx context.Context, q db.Querier, ws, wf uuid.UUID, live, next draft.Doc) (validate.Facts, error) {
	f := validate.Facts{Gates: d.Gates, HasEntitlement: func(k string) bool { return d.Entitlements.Has(ctx, ws, k) }}
	teams, err := d.Store.Teams(ctx, q, ws, wf)
	if err != nil {
		return f, err
	}
	f.Teams = []validate.TeamUse{}
	for _, t := range teams {
		mode, err := d.Modes.TransitionMode(ctx, q, ws, t)
		if err != nil {
			return f, err
		}
		f.Teams = append(f.Teams, validate.TeamUse{TeamID: t, Mode: mode})
	}
	removed := removedIDs(live, next)
	if f.IssueCount, err = d.Store.IssueCounts(ctx, q, ws, removed); err != nil {
		return f, err
	}
	if f.References, err = d.Store.References(ctx, q, ws, removed); err != nil {
		return f, err
	}
	roles, groups := subjectIDs(next)
	rs, err := d.Store.RolesExist(ctx, q, ws, roles)
	if err != nil {
		return f, err
	}
	gs, err := d.Store.GroupsExist(ctx, q, ws, groups)
	if err != nil {
		return f, err
	}
	f.RoleExists, f.GroupExists = func(id uuid.UUID) bool { return rs[id] }, func(id uuid.UUID) bool { return gs[id] }
	return f, nil
}

// removedIDs are the live statuses the draft lacks and no completed plan accounts for.
func removedIDs(live, next draft.Doc) []uuid.UUID {
	have := map[uuid.UUID]bool{}
	for _, s := range next.Statuses {
		have[s.ID] = true
	}
	for _, x := range next.Deletions {
		have[x.StatusID] = true
	}
	var out []uuid.UUID
	for _, s := range live.Statuses {
		if !have[s.ID] {
			out = append(out, s.ID)
		}
	}
	return out
}

func subjectIDs(doc draft.Doc) (roles, groups []uuid.UUID) {
	for _, t := range doc.Transitions {
		for _, s := range t.ACL {
			if s.RoleID != nil {
				roles = append(roles, *s.RoleID)
			}
			if s.GroupID != nil {
				groups = append(groups, *s.GroupID)
			}
		}
	}
	return roles, groups
}
