package config

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	rebaseDraft = `UPDATE config_drafts SET document = $3::jsonb, base_version = $4, status = $5, validated_at = NULL, version = version + 1,
 validation = CASE WHEN $6::jsonb IS NULL THEN NULL ELSE jsonb_build_object('unresolved', $6::jsonb) END WHERE workspace_id = $1 AND id = $2`
	resolveDraft = `UPDATE config_drafts SET status = $4, validation = NULL, validated_at = NULL, version = version + 1, updated_by_id = $3 WHERE workspace_id = $1 AND id = $2`
)

// Rebase merges the live state into the draft (03 4.4 step 2): base is the snapshot of the draft's base version, live the domain's snapshot, draft the
// document. The draft moves to the live version. Members both sides changed differently keep the DRAFT's value and come back as Conflicts by JSON
// pointer; with conflicts the draft becomes 'conflicted' with an unresolved mark and cannot be published. While the mark is set EVERY Rebase is refused
// (ErrUnresolved), whether or not live moved again: only Resolve clears it. A draft that is merely behind (conflicted by a publish) has no mark and is
// rebased normally. When the base snapshot is gone (pruned) nothing is merged: the draft is kept whole and every pointer where live and draft differ
// is a conflict.
func (e *Service) Rebase(ctx context.Context, tx db.Tx, id uuid.UUID) (Draft, []Conflict, error) {
	ws, d, dom, err := e.lockedDraft(ctx, tx, id)
	if err != nil {
		return Draft{}, nil, err
	}
	if d.unresolved {
		return Draft{}, nil, conflict(ErrUnresolved, nil)
	}
	s := d.subjectOf()
	cur, _, err := latest(ctx, tx, ws, s)
	if err != nil {
		return Draft{}, nil, err
	}
	if d.base == cur {
		return d.out(), []Conflict{}, nil
	}
	live, err := dom.Snapshot(ctx, tx, ws, s)
	if err != nil {
		return Draft{}, nil, err
	}
	merged, conflicts, err := e.mergeDraft(ctx, tx, ws, d, live)
	if err != nil {
		return Draft{}, nil, err
	}
	status, mark := "open", []byte(nil)
	if len(conflicts) > 0 {
		status = "conflicted"
		if mark, _, err = newMark(conflicts); err != nil {
			return Draft{}, nil, err
		}
	}
	if _, err := execSQL(ctx, tx, rebaseDraft, ws, id, []byte(merged), cur, status, mark); err != nil {
		return Draft{}, nil, mapWrite(err)
	}
	d.doc, d.base, d.status, d.version, d.mark = merged, cur, status, d.version+1, mark
	return d.out(), conflicts, nil
}

// Resolve is the editor's acknowledgement of the conflicts a Rebase reported (ErrNotUnresolved when there are none). The token is the one the draft
// carried when the editor saw the conflicts (Draft.ConflictToken, from Rebase or from Open); a token that is not the current one (a newer Rebase made
// new conflicts meanwhile) is refused with ErrStaleConflict and changes nothing. When the draft still sits on the live
// version it becomes open. When live advanced meanwhile it stays conflicted with the mark cleared, behind the live version: the acknowledgement covered
// the conflicts the editor saw, not the new changes, so the next step is a Rebase, which merges again and marks again if it finds conflicts.
func (e *Service) Resolve(ctx context.Context, tx db.Tx, id uuid.UUID, token uuid.UUID, by uuid.UUID) (Draft, error) {
	ws, d, _, err := e.lockedDraft(ctx, tx, id)
	if err != nil {
		return Draft{}, err
	}
	if !d.unresolved {
		return Draft{}, conflict(ErrNotUnresolved, nil)
	}
	if cur, _ := d.conflictInfo(); cur != token {
		return Draft{}, conflict(ErrStaleConflict, map[string]any{"conflict_token": cur})
	}
	cur, _, err := latest(ctx, tx, ws, d.subjectOf())
	if err != nil {
		return Draft{}, err
	}
	status := "open"
	if d.base != cur {
		status = "conflicted"
	}
	if _, err := execSQL(ctx, tx, resolveDraft, ws, id, by, status); err != nil {
		return Draft{}, err
	}
	d.status, d.version, d.unresolved, d.mark = status, d.version+1, false, nil
	return d.out(), nil
}

// lockedDraft takes the epoch row, then the draft row, and checks the draft can be edited and its domain versioned.
func (e *Service) lockedDraft(ctx context.Context, tx db.Tx, id uuid.UUID) (uuid.UUID, *draftRow, Domain, error) {
	ws, err := workspaceOf(ctx)
	if err != nil {
		return ws, nil, nil, err
	}
	if err := lockEpochs(ctx, tx, ws); err != nil {
		return ws, nil, nil, err
	}
	d, err := loadDraft(ctx, tx, ws, id, true)
	if err != nil {
		return ws, nil, nil, err
	}
	if !d.editable() {
		return ws, nil, nil, conflict(ErrDraftNotOpen, nil)
	}
	dom, err := e.versioned(d.domain)
	return ws, d, dom, err
}

func (e *Service) mergeDraft(ctx context.Context, tx db.Tx, ws uuid.UUID, d *draftRow, live json.RawMessage) (json.RawMessage, []Conflict, error) {
	l, err := decode(live)
	if err != nil {
		return nil, nil, err
	}
	dr, err := decode(d.doc)
	if err != nil {
		return nil, nil, err
	}
	conflicts := []Conflict{}
	var base any
	if d.base > 0 {
		var snap json.RawMessage
		switch err := queryRow(ctx, tx, versionSnapshot, ws, d.domain, nilIfZero(d.subjectOf().ID), d.base).Scan(&snap); {
		case err == nil:
			if base, err = decode(snap); err != nil {
				return nil, nil, err
			}
			out, err := json.Marshal(merge3("", base, l, dr, &conflicts))
			return out, conflicts, err
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, nil, err
		}
	}
	for _, op := range diffValue("", l, dr, nil) {
		conflicts = append(conflicts, Conflict{Pointer: op.Path})
	}
	return d.doc, conflicts, nil
}
