package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const versionSnapshot = `SELECT snapshot FROM config_versions WHERE workspace_id = $1 AND domain = $2 AND subject_id IS NOT DISTINCT FROM $3 AND version = $4`

var restoreTitle = regexp.MustCompile(`^restore:([1-9][0-9]*)$`)

// restoredFrom reads the marker Restore leaves in the title of its draft: config_drafts has no column for the source version, so the title
// carries it until the draft is published (the version then records source 'restore' and restored_from_version).
func restoredFrom(title *string) (int, bool) {
	if title == nil {
		return 0, false
	}
	m := restoreTitle.FindStringSubmatch(*title)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil
}

// Restore opens a draft that holds the snapshot of an earlier version; publishing it writes version n+1 with source 'restore' (03 3.33). The
// snapshot meets the validation of the present on publish (a deleted status stays deleted unless the domain revives it).
func (e *Service) Restore(ctx context.Context, tx db.Tx, s Subject, version int, by uuid.UUID) (Draft, error) {
	ws, err := workspaceOf(ctx)
	if err != nil {
		return Draft{}, err
	}
	dom, err := e.versioned(s.Domain)
	if err != nil {
		return Draft{}, err
	}
	if err := e.gate(ctx, ws, dom); err != nil {
		return Draft{}, err
	}
	if err := lockEpochs(ctx, tx, ws); err != nil {
		return Draft{}, err
	}
	var open draftRow
	switch err := open.scan(queryRow(ctx, tx, draftOfSubj, ws, s.Domain, nilIfZero(s.ID))); {
	case err == nil:
		return Draft{}, conflict(ErrDraftExists, nil)
	case !errors.Is(err, pgx.ErrNoRows):
		return Draft{}, err
	}
	var snap json.RawMessage
	err = queryRow(ctx, tx, versionSnapshot, ws, s.Domain, nilIfZero(s.ID), version).Scan(&snap)
	if errors.Is(err, pgx.ErrNoRows) {
		return Draft{}, apperr.NotFound("config_version")
	}
	if err != nil {
		return Draft{}, err
	}
	return e.create(ctx, tx, ws, s, snap, fmt.Sprintf("restore:%d", version), by)
}
