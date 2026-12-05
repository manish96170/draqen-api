package config

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// draftRow is the part of config_drafts the engine reads.
type draftRow struct {
	id      uuid.UUID
	domain  string
	subject *uuid.UUID
	title   *string
	doc     json.RawMessage
	base    int
	status  string
	version int
	// unresolved: a Rebase reported conflicts nobody acknowledged yet (kept as the key "unresolved" of the validation column, which Save and Validate preserve)
	unresolved bool
}

const (
	draftCols    = `id, domain, subject_id, title, document, base_version, status, version, coalesce(validation ? 'unresolved', false)`
	draftByID    = `SELECT ` + draftCols + ` FROM config_drafts WHERE workspace_id = $1 AND id = $2`
	draftLocked  = draftByID + ` FOR UPDATE`
	draftOfSubj  = `SELECT ` + draftCols + ` FROM config_drafts WHERE workspace_id = $1 AND domain = $2 AND subject_id IS NOT DISTINCT FROM $3 AND status IN ('open', 'publishing', 'conflicted') FOR UPDATE`
	insertDraft  = `INSERT INTO config_drafts (id, workspace_id, domain, subject_id, title, document, base_version, created_by_id, updated_by_id) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $8)`
	saveDraft    = `UPDATE config_drafts SET document = $3::jsonb, version = version + 1, updated_by_id = $5, validation = CASE WHEN validation ? 'unresolved' THEN jsonb_build_object('unresolved', validation->'unresolved') ELSE NULL END, validated_at = NULL WHERE workspace_id = $1 AND id = $2 AND version = $4 AND status IN ('open', 'conflicted') RETURNING ` + draftCols
	discardDraft = `UPDATE config_drafts SET status = 'discarded', discarded_at = $3, version = version + 1, updated_by_id = $4 WHERE workspace_id = $1 AND id = $2`
)

func (d *draftRow) scan(r pgx.Row) error {
	return r.Scan(&d.id, &d.domain, &d.subject, &d.title, &d.doc, &d.base, &d.status, &d.version, &d.unresolved)
}

func (d *draftRow) subjectOf() Subject {
	s := Subject{Domain: d.domain}
	if d.subject != nil {
		s.ID = *d.subject
	}
	return s
}

func (d *draftRow) out() Draft {
	return Draft{ID: d.id, Subject: d.subjectOf(), Version: d.version, BaseVersion: d.base, Document: d.doc, Status: d.status}
}

func (d *draftRow) editable() bool { return d.status == "open" || d.status == "conflicted" }

func loadDraft(ctx context.Context, tx db.Tx, ws, id uuid.UUID, lock bool) (*draftRow, error) {
	var d draftRow
	var err error
	if lock {
		err = d.scan(queryRow(ctx, tx, draftLocked, ws, id))
	} else {
		err = d.scan(queryRow(ctx, tx, draftByID, ws, id))
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.NotFound("config_draft")
	}
	return &d, err
}
