package config

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
)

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
	if err := lockEpochs(ctx, tx, ws); err != nil {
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
	if err := lockEpochs(ctx, tx, ws); err != nil {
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
