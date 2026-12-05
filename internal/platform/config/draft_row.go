package config

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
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
	// unresolved: a Rebase reported conflicts nobody acknowledged yet (kept as the key "unresolved" of the validation column, which Save and Validate preserve)
	unresolved bool
	mark       json.RawMessage // the unresolved mark: {"token": uuid, "pointers": [...]}, nil when there is none
}

const (
	draftCols    = `id, domain, subject_id, title, document, base_version, status, version, validation->'unresolved'`
	draftByID    = `SELECT ` + draftCols + ` FROM config_drafts WHERE workspace_id = $1 AND id = $2`
	draftLocked  = draftByID + ` FOR UPDATE`
	draftOfSubj  = `SELECT ` + draftCols + ` FROM config_drafts WHERE workspace_id = $1 AND domain = $2 AND subject_id IS NOT DISTINCT FROM $3 AND status IN ('open', 'publishing', 'conflicted') FOR UPDATE`
	insertDraft  = `INSERT INTO config_drafts (id, workspace_id, domain, subject_id, title, document, base_version, created_by_id, updated_by_id) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $8)`
	saveDraft    = `UPDATE config_drafts SET document = $3::jsonb, version = version + 1, updated_by_id = $5, validation = CASE WHEN validation ? 'unresolved' THEN jsonb_build_object('unresolved', validation->'unresolved') ELSE NULL END, validated_at = NULL WHERE workspace_id = $1 AND id = $2 AND version = $4 AND status IN ('open', 'conflicted') RETURNING ` + draftCols
	discardDraft = `UPDATE config_drafts SET status = 'discarded', discarded_at = $3, version = version + 1, updated_by_id = $4 WHERE workspace_id = $1 AND id = $2`
)

func (d *draftRow) scan(r pgx.Row) error {
	if err := r.Scan(&d.id, &d.domain, &d.subject, &d.title, &d.doc, &d.base, &d.status, &d.version, &d.mark); err != nil {
		return err
	}
	d.unresolved = len(d.mark) > 0
	return nil
}

func (d *draftRow) subjectOf() Subject {
	s := Subject{Domain: d.domain}
	if d.subject != nil {
		s.ID = *d.subject
	}
	return s
}

func (d *draftRow) out() Draft {
	out := Draft{ID: d.id, Subject: d.subjectOf(), Version: d.version, BaseVersion: d.base, Document: d.doc, Status: d.status}
	out.ConflictToken, out.Conflicts = d.conflictInfo()
	return out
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

// conflictMark is what a Rebase with conflicts persists: a token that names THIS set of conflicts, and the JSON pointers.
type conflictMark struct {
	Token    uuid.UUID `json:"token"`
	Pointers []string  `json:"pointers"`
}

func newMark(cs []Conflict) ([]byte, uuid.UUID, error) {
	m := conflictMark{Token: ids.New(), Pointers: make([]string, 0, len(cs))}
	for _, c := range cs {
		m.Pointers = append(m.Pointers, c.Pointer)
	}
	b, err := json.Marshal(m)
	return b, m.Token, err
}

func (d *draftRow) conflictInfo() (uuid.UUID, []Conflict) {
	var m conflictMark
	if len(d.mark) == 0 || json.Unmarshal(d.mark, &m) != nil {
		return uuid.Nil, nil
	}
	cs := make([]Conflict, 0, len(m.Pointers))
	for _, p := range m.Pointers {
		cs = append(cs, Conflict{Pointer: p})
	}
	return m.Token, cs
}
