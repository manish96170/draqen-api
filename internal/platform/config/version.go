package config

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const (
	latestSQL      = `SELECT version, id FROM config_versions WHERE workspace_id = $1 AND domain = $2 AND subject_id IS NOT DISTINCT FROM $3 ORDER BY version DESC LIMIT 1`
	markPublishing = `UPDATE config_drafts SET status = 'publishing', updated_by_id = $3 WHERE workspace_id = $1 AND id = $2`
	markConflicted = `UPDATE config_drafts SET status = 'conflicted' WHERE workspace_id = $1 AND id = $2`
	// One statement appends the version and closes the draft: the foreign key from the draft to the version is checked at the end of the
	// statement, when the version exists.
	commitVersion = `WITH v AS (INSERT INTO config_versions (id, workspace_id, domain, subject_id, version, snapshot, diff, source, restored_from_version, comment, checksum, published_by_type, published_by_id, published_at)
 VALUES ($3, $1, $4, $5, $6, $7::jsonb, $8::jsonb, $9, $10, $11, $12, $13, $14, $15) RETURNING id)
UPDATE config_drafts d SET status = 'published', published_version_id = v.id, published_at = $15, version = d.version + 1, updated_by_id = $14 FROM v WHERE d.workspace_id = $1 AND d.id = $2`
)

type liveState struct {
	live     json.RawMessage
	cur      int
	previous uuid.UUID
	warnings int
}

// latest is the highest version number of the subject and the id of that version (0 and Nil when it has none).
func latest(ctx context.Context, tx db.Tx, ws uuid.UUID, s Subject) (int, uuid.UUID, error) {
	var n int
	var id uuid.UUID
	err := queryRow(ctx, tx, latestSQL, ws, s.Domain, nilIfZero(s.ID)).Scan(&n, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, uuid.Nil, nil
	}
	return n, id, err
}

// check reads the live snapshot and version. A draft whose base moved becomes conflicted, a draft the domain rejects goes back to open with the result;
// both come back as an early Version (no error), after only that status write.
func (e *Service) check(ctx context.Context, tx db.Tx, ws uuid.UUID, dom Domain, d *draftRow) (liveState, *Version, error) {
	s := d.subjectOf()
	live, err := dom.Snapshot(ctx, tx, ws, s)
	if err != nil {
		return liveState{}, nil, err
	}
	cur, prev, err := latest(ctx, tx, ws, s)
	if err != nil {
		return liveState{}, nil, err
	}
	if cur != d.base {
		_, err := execSQL(ctx, tx, markConflicted, ws, d.id)
		return liveState{}, &Version{Subject: s, Outcome: OutcomeConflicted}, err
	}
	v, err := runValidation(ctx, tx, dom, ws, s, d.doc)
	if err != nil {
		return liveState{}, nil, err
	}
	if !v.OK {
		return liveState{}, &Version{Subject: s, Outcome: OutcomeInvalid, Validation: v}, reopen(ctx, tx, ws, d, v)
	}
	return liveState{live: live, cur: cur, previous: prev, warnings: len(v.Warnings)}, nil, nil
}

// reopen puts the draft back to open with the validation it failed.
func reopen(ctx context.Context, tx db.Tx, ws uuid.UUID, d *draftRow, v Validation) error {
	at := clock.From(ctx).Now().UTC()
	raw, err := encodeValidation(v, at.Format("2006-01-02T15:04:05Z"))
	if err == nil {
		_, err = execSQL(ctx, tx, reopenDraft, ws, d.id, raw, at)
	}
	return err
}

func commit(ctx context.Context, tx db.Tx, ws uuid.UUID, d *draftRow, vid uuid.UUID, num int, diff json.RawMessage, o pubOpts) error {
	sum, err := Checksum(d.doc)
	if err != nil {
		return err
	}
	by := "user"
	if a, ok := reqctx.ActorFrom(ctx); ok && a.ActorType != "" {
		by = string(a.ActorType)
	}
	var comment any
	if o.comment != "" {
		comment = o.comment
	}
	_, err = execSQL(ctx, tx, commitVersion, ws, d.id, vid, d.domain, d.subject, num, []byte(d.doc), []byte(diff), o.source, o.restoredFrom, comment, sum, by, o.by,
		clock.From(ctx).Now().UTC())
	return err
}
