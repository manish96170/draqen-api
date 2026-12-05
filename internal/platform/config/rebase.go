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
	rebaseDraft = `UPDATE config_drafts SET document = $3::jsonb, base_version = $4, status = 'open', validation = NULL, validated_at = NULL, version = version + 1 WHERE workspace_id = $1 AND id = $2`
)

// Rebase merges the live state into the draft (03 4.4 step 2): base is the snapshot of the draft's base version, live the domain's snapshot,
// draft the document. The draft moves to the live version. Members both sides changed differently keep the DRAFT's value and come back as
// Conflicts by JSON pointer, so the editor reviews exactly those; a base version already pruned makes every difference a conflict.
func (e *Service) Rebase(ctx context.Context, tx db.Tx, id uuid.UUID) (Draft, []Conflict, error) {
	ws, err := workspaceOf(ctx)
	if err != nil {
		return Draft{}, nil, err
	}
	d, err := loadDraft(ctx, tx, ws, id, true)
	if err != nil {
		return Draft{}, nil, err
	}
	if !d.editable() {
		return Draft{}, nil, conflict(ErrDraftNotOpen, nil)
	}
	dom, err := e.versioned(d.domain)
	if err != nil {
		return Draft{}, nil, err
	}
	s := d.subjectOf()
	cur, _, err := latest(ctx, tx, ws, s)
	if err != nil {
		return Draft{}, nil, err
	}
	live, err := dom.Snapshot(ctx, tx, ws, s)
	if err != nil {
		return Draft{}, nil, err
	}
	merged, conflicts, err := e.mergeDraft(ctx, tx, ws, d, live)
	if err != nil {
		return Draft{}, nil, err
	}
	if _, err := execSQL(ctx, tx, rebaseDraft, ws, id, []byte(merged), cur); err != nil {
		return Draft{}, nil, err
	}
	d.doc, d.base, d.status, d.version = merged, cur, "open", d.version+1
	return d.out(), conflicts, nil
}

func (e *Service) mergeDraft(ctx context.Context, tx db.Tx, ws uuid.UUID, d *draftRow, live json.RawMessage) (json.RawMessage, []Conflict, error) {
	var base any = absent{}
	if d.base > 0 {
		var snap json.RawMessage
		err := queryRow(ctx, tx, versionSnapshot, ws, d.domain, nilIfZero(d.subjectOf().ID), d.base).Scan(&snap)
		switch {
		case err == nil:
			if base, err = decode(snap); err != nil {
				return nil, nil, err
			}
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, nil, err
		}
	}
	l, err := decode(live)
	if err != nil {
		return nil, nil, err
	}
	dr, err := decode(d.doc)
	if err != nil {
		return nil, nil, err
	}
	conflicts := []Conflict{}
	out, err := json.Marshal(merge3("", base, l, dr, &conflicts))
	return out, conflicts, err
}
