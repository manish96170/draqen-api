package publish

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

const (
	sqlEdges = `-- name: PubEdges :many
SELECT id, from_status_id, to_status_id, name_i18n, is_enabled, access_mode, sort_key
FROM workflow_transitions WHERE workspace_id = $1 AND workflow_id = $2 ORDER BY sort_key, id`
	sqlACL = `-- name: PubACL :many
SELECT a.transition_id, a.subject_type, a.role_id, a.group_id, coalesce(a.member_type, ''), a.effect
FROM workflow_transition_acl a JOIN workflow_transitions t ON t.workspace_id = a.workspace_id AND t.id = a.transition_id
WHERE a.workspace_id = $1 AND t.workflow_id = $2 ORDER BY a.transition_id, a.subject_type, a.role_id, a.group_id, a.member_type`
	sqlGates = `-- name: PubGates :many
SELECT id, transition_id, gate_type, config, config_schema_version, when_filter, message_i18n, position, is_enabled
FROM workflow_gates WHERE workspace_id = $1 AND workflow_id = $2 ORDER BY transition_id, position, id`
)

func loadTransitions(ctx context.Context, q db.Querier, ws, wf uuid.UUID) ([]draft.Transition, error) {
	rows, err := q.Query(ctx, sqlEdges, ws, wf)
	if err != nil {
		return nil, fmt.Errorf("publish: load transitions: %w", err)
	}
	defer rows.Close()
	out := []draft.Transition{}
	idx := map[uuid.UUID]int{}
	for rows.Next() {
		var t draft.Transition
		var name []byte
		if err := rows.Scan(&t.ID, &t.FromStatusID, &t.ToStatusID, &name, &t.IsEnabled, &t.AccessMode, &t.SortKey); err != nil {
			return nil, fmt.Errorf("publish: scan transition: %w", err)
		}
		if err := unmarshalMap(name, &t.NameI18n); err != nil {
			return nil, err
		}
		t.ACL, t.Gates = []draft.Subject{}, []draft.Gate{}
		idx[t.ID] = len(out)
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err := loadACL(ctx, q, ws, wf, out, idx); err != nil {
		return nil, err
	}
	return out, loadGates(ctx, q, ws, wf, out, idx)
}

func loadACL(ctx context.Context, q db.Querier, ws, wf uuid.UUID, ts []draft.Transition, idx map[uuid.UUID]int) error {
	rows, err := q.Query(ctx, sqlACL, ws, wf)
	if err != nil {
		return fmt.Errorf("publish: load acl: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var tid uuid.UUID
		var s draft.Subject
		if err := rows.Scan(&tid, &s.SubjectType, &s.RoleID, &s.GroupID, &s.MemberType, &s.Effect); err != nil {
			return fmt.Errorf("publish: scan acl: %w", err)
		}
		if i, ok := idx[tid]; ok {
			ts[i].ACL = append(ts[i].ACL, s)
		}
	}
	return rows.Err()
}

func loadGates(ctx context.Context, q db.Querier, ws, wf uuid.UUID, ts []draft.Transition, idx map[uuid.UUID]int) error {
	rows, err := q.Query(ctx, sqlGates, ws, wf)
	if err != nil {
		return fmt.Errorf("publish: load gates: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var g draft.Gate
		var msg []byte
		if err := rows.Scan(&g.ID, &g.TransitionID, &g.GateType, &g.Config, &g.ConfigSchemaVersion, &g.WhenFilter, &msg, &g.Position, &g.IsEnabled); err != nil {
			return fmt.Errorf("publish: scan gate: %w", err)
		}
		if err := unmarshalMap(msg, &g.MessageI18n); err != nil {
			return err
		}
		if i, ok := idx[g.TransitionID]; ok {
			ts[i].Gates = append(ts[i].Gates, g)
		}
	}
	return rows.Err()
}
