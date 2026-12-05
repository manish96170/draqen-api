package config

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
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
}

const (
	draftCols    = `id, domain, subject_id, title, document, base_version, status, version`
	draftByID    = `SELECT ` + draftCols + ` FROM config_drafts WHERE workspace_id = $1 AND id = $2`
	draftLocked  = draftByID + ` FOR UPDATE`
	draftOfSubj  = `SELECT ` + draftCols + ` FROM config_drafts WHERE workspace_id = $1 AND domain = $2 AND subject_id IS NOT DISTINCT FROM $3 AND status IN ('open', 'publishing', 'conflicted') FOR UPDATE`
	insertDraft  = `INSERT INTO config_drafts (id, workspace_id, domain, subject_id, title, document, base_version, created_by_id, updated_by_id) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $8)`
	saveDraft    = `UPDATE config_drafts SET document = $3::jsonb, version = version + 1, updated_by_id = $5, validation = NULL, validated_at = NULL WHERE workspace_id = $1 AND id = $2 AND version = $4 AND status IN ('open', 'conflicted') RETURNING ` + draftCols
	discardDraft = `UPDATE config_drafts SET status = 'discarded', discarded_at = $3, version = version + 1, updated_by_id = $4 WHERE workspace_id = $1 AND id = $2`
)

func (d *draftRow) scan(r pgx.Row) error {
	return r.Scan(&d.id, &d.domain, &d.subject, &d.title, &d.doc, &d.base, &d.status, &d.version)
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

// Open returns the open draft of the subject, or creates one from the live snapshot (one shared draft per subject, 03 3.32).
func (e *Service) Open(ctx context.Context, tx db.Tx, s Subject, by uuid.UUID) (Draft, error) {
	ws, err := workspaceOf(ctx)
	if err != nil {
		return Draft{}, err
	}
	dom, err := e.domain(s.Domain)
	if err != nil {
		return Draft{}, err
	}
	if err := e.gate(ctx, ws, dom); err != nil {
		return Draft{}, err
	}
	if err := lockEpochs(ctx, tx, ws); err != nil {
		return Draft{}, err
	}
	var d draftRow
	switch err := d.scan(queryRow(ctx, tx, draftOfSubj, ws, s.Domain, nilIfZero(s.ID))); {
	case err == nil:
		return d.out(), nil
	case !errors.Is(err, pgx.ErrNoRows):
		return Draft{}, err
	}
	live, err := dom.Snapshot(ctx, tx, ws, s)
	if err != nil {
		return Draft{}, err
	}
	return e.create(ctx, tx, ws, s, live, "", by)
}

// create inserts an open draft of doc based on the live version of the subject.
func (e *Service) create(ctx context.Context, tx db.Tx, ws uuid.UUID, s Subject, doc json.RawMessage, title string, by uuid.UUID) (Draft, error) {
	if err := checkDoc(doc); err != nil {
		return Draft{}, err
	}
	cur, _, err := latest(ctx, tx, ws, s)
	if err != nil {
		return Draft{}, err
	}
	var t any
	if title != "" {
		t = title
	}
	id := ids.New()
	if _, err := execSQL(ctx, tx, insertDraft, id, ws, s.Domain, nilIfZero(s.ID), t, []byte(doc), cur, by); err != nil {
		return Draft{}, mapWrite(err)
	}
	return Draft{ID: id, Subject: s, Version: 1, BaseVersion: cur, Document: doc, Status: "open"}, nil
}

// Save replaces the document when expectedVersion is the stored editor version; the stored validation is dropped.
func (e *Service) Save(ctx context.Context, tx db.Tx, id uuid.UUID, doc json.RawMessage, expectedVersion int, by uuid.UUID) (Draft, error) {
	ws, err := workspaceOf(ctx)
	if err != nil {
		return Draft{}, err
	}
	if err := checkDoc(doc); err != nil {
		return Draft{}, err
	}
	var d draftRow
	err = d.scan(queryRow(ctx, tx, saveDraft, ws, id, []byte(doc), expectedVersion, by))
	if err == nil {
		return d.out(), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Draft{}, mapWrite(err)
	}
	cur, err := loadDraft(ctx, tx, ws, id, false)
	switch {
	case err != nil:
		return Draft{}, err
	case !cur.editable():
		return Draft{}, conflict(ErrDraftNotOpen, nil)
	}
	return Draft{}, conflict(ErrStaleVersion, map[string]any{"version": cur.version})
}

// Discard closes an open or conflicted draft; config_draft.discarded is emitted.
func (e *Service) Discard(ctx context.Context, tx db.Tx, id uuid.UUID, by uuid.UUID) error {
	ws, err := workspaceOf(ctx)
	if err != nil {
		return err
	}
	d, err := loadDraft(ctx, tx, ws, id, true)
	if err != nil {
		return err
	}
	if !d.editable() {
		return conflict(ErrDraftNotOpen, nil)
	}
	if _, err := execSQL(ctx, tx, discardDraft, ws, id, clock.From(ctx).Now().UTC(), by); err != nil {
		return err
	}
	return emitDiscarded(ctx, tx, d)
}
