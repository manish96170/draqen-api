package publish

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

const (
	sqlDropRefs = `-- name: PubDropRefs :exec
DELETE FROM config_references WHERE workspace_id = $1 AND referrer_type = 'workflow_gate' AND referrer_id = ANY($2::uuid[])`
	sqlInsertRef = `-- name: PubInsertRef :exec
INSERT INTO config_references (id, workspace_id, referrer_type, referrer_id, target_type, target_id, ref_path)
VALUES ($1, $2, 'workflow_gate', $3, $4, $5, $6) ON CONFLICT ON CONSTRAINT uq_config_references_ref DO NOTHING`
)

type ref struct {
	kind, path string
	target     uuid.UUID
}

// gateRefs are the statuses and the fields a gate names (F06 8.4 step 2). The statuses are the endpoints of the transition the gate sits on.
// Fields are named by key in the gate config ("builtin:..." or "custom:key"), not by id, so they are not recorded as references here.
func gateRefs(g draft.Gate, ends EdgeEnds) []ref {
	out := []ref{{"status", "/to_status_id", ends.To}}
	if ends.From != nil {
		out = append(out, ref{"status", "/from_status_id", *ends.From})
	}
	return out
}

// refreshReferences rewrites the config_references of every gate the plan adds, updates or removes.
func refreshReferences(ctx context.Context, tx db.Tx, ws uuid.UUID, p Plan) error {
	var drop []uuid.UUID
	for _, g := range p.GatesRemoved {
		drop = append(drop, g.ID)
	}
	touched := append(append([]draft.Gate{}, p.GatesAdded...), p.GatesUpdated...)
	for _, t := range p.TransUpdated {
		touched = append(touched, t.Gates...)
	}
	for _, g := range touched {
		drop = append(drop, g.ID)
	}
	ss := []stmt{}
	if len(drop) > 0 {
		ss = append(ss, stmt{sqlDropRefs, []any{ws, drop}, false})
	}
	seen := map[uuid.UUID]bool{}
	for _, g := range touched {
		if seen[g.ID] {
			continue
		}
		seen[g.ID] = true
		for _, r := range gateRefs(g, p.Ends[g.TransitionID]) {
			ss = append(ss, stmt{sqlInsertRef, []any{ids.New(), ws, g.ID, r.kind, r.target, r.path}, false})
		}
	}
	return run(ctx, tx, ss)
}
