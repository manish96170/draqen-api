package publish

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

const (
	sqlDeleteTransition = `-- name: PubDeleteTransition :exec
DELETE FROM workflow_transitions WHERE workspace_id = $1 AND workflow_id = $2 AND id = $3`
	sqlInsertTransition = `-- name: PubInsertTransition :exec
INSERT INTO workflow_transitions (id, workspace_id, workflow_id, from_status_id, to_status_id, name_i18n, is_enabled, access_mode, sort_key)
VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9)`
	sqlUpdateTransition = `-- name: PubUpdateTransition :exec
UPDATE workflow_transitions SET from_status_id = $4, to_status_id = $5, name_i18n = $6::jsonb, is_enabled = $7, access_mode = $8, sort_key = $9, version = version + 1
WHERE workspace_id = $2 AND workflow_id = $3 AND id = $1`
	sqlClearACL = `-- name: PubClearACL :exec
DELETE FROM workflow_transition_acl WHERE workspace_id = $1 AND transition_id = $2`
	sqlInsertACL = `-- name: PubInsertACL :exec
INSERT INTO workflow_transition_acl (id, workspace_id, transition_id, subject_type, role_id, group_id, member_type, effect)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
)

func transArgs(ws, wf uuid.UUID, t draft.Transition) []any {
	var name any
	if len(t.NameI18n) > 0 {
		name, _ = json.Marshal(t.NameI18n)
	}
	return []any{t.ID, ws, wf, t.FromStatusID, t.ToStatusID, name, t.IsEnabled, t.AccessMode, t.SortKey}
}

// writeTransitions deletes first (the edge unique constraint is deferred, so a swapped edge is fine either way), then upserts, then replaces the
// ACL of every transition whose entries differ. Removed transitions cascade their ACL and gates in the database.
func writeTransitions(ctx context.Context, tx db.Tx, ws uuid.UUID, p Plan) error {
	var ss []stmt
	for _, t := range p.TransRemoved {
		ss = append(ss, stmt{sqlDeleteTransition, []any{ws, p.Workflow, t.ID}, true})
	}
	for _, t := range p.TransAdded {
		ss = append(ss, stmt{sqlInsertTransition, transArgs(ws, p.Workflow, t), true})
	}
	for _, t := range p.TransUpdated {
		ss = append(ss, stmt{sqlUpdateTransition, transArgs(ws, p.Workflow, t), true})
	}
	acl := append(append([]draft.Transition{}, p.TransAdded...), p.ACLReplaced...)
	for _, t := range acl {
		ss = append(ss, stmt{sqlClearACL, []any{ws, t.ID}, false})
		for _, s := range t.ACL {
			ss = append(ss, stmt{sqlInsertACL, []any{ids.New(), ws, t.ID, s.SubjectType, s.RoleID, s.GroupID, textOrNil(s.MemberType), s.Effect}, true})
		}
	}
	return run(ctx, tx, ss)
}
