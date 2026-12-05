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
	rebaseDraft  = `UPDATE config_drafts SET document = $3::jsonb, base_version = $4, status = $5, validation = NULL, validated_at = NULL, version = version + 1 WHERE workspace_id = $1 AND id = $2`
	resolveDraft = `UPDATE config_drafts SET status = 'open', version = version + 1, updated_by_id = $3 WHERE workspace_id = $1 AND id = $2`
)

// Rebase merges the live state into the draft (03 4.4 step 2): base is the snapshot of the draft's base version, live the domain's snapshot, draft the
// document. The draft moves to the live version. Members both sides changed differently keep the DRAFT's value and come back as Conflicts by JSON
// pointer; with conflicts the draft stays (becomes) 'conflicted' and cannot be published until Resolve says the editor reviewed them. When the base
// snapshot is gone (pruned) nothing is merged: the draft is kept whole and every pointer where live and draft differ is a conflict.
func (e *Service) Rebase(ctx context.Context, tx db.Tx, id uuid.UUID) (Draft, []Conflict, error) {
	ws, d, dom, err := e.lockedDraft(ctx, tx, id)
	if err != nil {
		return Draft{}, nil, err
	}
	s := d.subjectOf()
	cur, _, err := latest(ctx, tx, ws, s)
	if err != nil {
		return Draft{}, nil, err
	}
	switch {
	case d.status == "conflicted" && d.base == cur:
		return Draft{}, nil, conflict(ErrUnresolved, nil)
	case d.base == cur:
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
	status := "open"
	if len(conflicts) > 0 {
		status = "conflicted"
	}
	if _, err := execSQL(ctx, tx, rebaseDraft, ws, id, []byte(merged), cur, status); err != nil {
		return Draft{}, nil, mapWrite(err)
	}
	d.doc, d.base, d.status, d.version = merged, cur, status, d.version+1
	return d.out(), conflicts, nil
}

// Resolve is the editor's acknowledgement of the conflicts a Rebase reported: a conflicted draft that already sits on the live version becomes open.
// A draft whose base is behind the live version must be rebased first.
func (e *Service) Resolve(ctx context.Context, tx db.Tx, id uuid.UUID, by uuid.UUID) (Draft, error) {
	ws, d, _, err := e.lockedDraft(ctx, tx, id)
	if err != nil {
		return Draft{}, err
	}
	cur, _, err := latest(ctx, tx, ws, d.subjectOf())
	switch {
	case err != nil:
		return Draft{}, err
	case d.status != "conflicted":
		return Draft{}, conflict(ErrDraftNotOpen, nil)
	case d.base != cur:
		return Draft{}, conflict(ErrBaseConflict, map[string]any{"base_version": d.base, "live_version": cur})
	}
	if _, err := execSQL(ctx, tx, resolveDraft, ws, id, by); err != nil {
		return Draft{}, err
	}
	d.status, d.version = "open", d.version+1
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
