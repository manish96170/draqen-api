package config

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const initEpochsSQL = `INSERT INTO config_epochs (workspace_id) VALUES ($1) ON CONFLICT (workspace_id) DO NOTHING`

const lockEpochsSQL = `SELECT workflow_epoch FROM config_epochs WHERE workspace_id = $1 FOR UPDATE`

func execBump(ctx context.Context, tx db.Tx, ws uuid.UUID, kind string) (pgconn.CommandTag, error) {
	switch kind {
	case "fields":
		return execSQL(ctx, tx, `UPDATE config_epochs SET fields_epoch = fields_epoch + 1 WHERE workspace_id = $1`, ws)
	case "workflow":
		return execSQL(ctx, tx, `UPDATE config_epochs SET workflow_epoch = workflow_epoch + 1 WHERE workspace_id = $1`, ws)
	case "terminology":
		return execSQL(ctx, tx, `UPDATE config_epochs SET terminology_epoch = terminology_epoch + 1 WHERE workspace_id = $1`, ws)
	case "settings":
		return execSQL(ctx, tx, `UPDATE config_epochs SET settings_epoch = settings_epoch + 1 WHERE workspace_id = $1`, ws)
	case "branding":
		return execSQL(ctx, tx, `UPDATE config_epochs SET branding_epoch = branding_epoch + 1 WHERE workspace_id = $1`, ws)
	case "regional":
		return execSQL(ctx, tx, `UPDATE config_epochs SET regional_epoch = regional_epoch + 1 WHERE workspace_id = $1`, ws)
	case "roles":
		return execSQL(ctx, tx, `UPDATE config_epochs SET roles_epoch = roles_epoch + 1 WHERE workspace_id = $1`, ws)
	case "rules":
		return execSQL(ctx, tx, `UPDATE config_epochs SET rules_epoch = rules_epoch + 1 WHERE workspace_id = $1`, ws)
	}
	return pgconn.CommandTag{}, fmt.Errorf("%w: %q", ErrUnknownEpoch, kind)
}

func checkWorkspace(ctx context.Context, ws uuid.UUID) error {
	got, err := workspaceOf(ctx)
	if err != nil {
		return err
	}
	if ws != got {
		return fmt.Errorf("%w: workspace differs from the transaction's", ErrNoTxContext)
	}
	return nil
}

// Init creates the epoch row of a workspace (01 calls it with the workspace); a second call changes nothing.
func Init(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
	if err := checkWorkspace(ctx, ws); err != nil {
		return err
	}
	_, err := execSQL(ctx, tx, initEpochsSQL, ws)
	return err
}

// Bump increments config_epochs.<kind>_epoch (fields, workflow, terminology, settings, branding, regional, roles, rules) in the caller's
// transaction; the row is created when the workspace has none. The row lock is lock-order step 1 (data-model/02 3.1), so publish takes it first
// (lockEpochs) and a bump later in the transaction acquires nothing new.
func Bump(ctx context.Context, tx db.Tx, ws uuid.UUID, kind string) error {
	if err := checkWorkspace(ctx, ws); err != nil {
		return err
	}
	tag, err := execBump(ctx, tx, ws, kind)
	if err != nil || tag.RowsAffected() == 1 {
		return err
	}
	if _, err := execSQL(ctx, tx, initEpochsSQL, ws); err != nil {
		return err
	}
	_, err = execBump(ctx, tx, ws, kind)
	return err
}

// lockEpochs locks the epoch row of the workspace for the rest of the transaction (lock-order step 1) and creates it when missing. Every engine call that
// reads the live state and then writes (Open, Restore, Rebase, Resolve, Publish, DirectPublish) takes it FIRST, before any draft row, so a concurrent publish
// of any subject cannot slip between the snapshot and the version read, and the two orders cannot deadlock.
func lockEpochs(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
	var n int64
	err := queryRow(ctx, tx, lockEpochsSQL, ws).Scan(&n)
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if _, err := execSQL(ctx, tx, initEpochsSQL, ws); err != nil {
		return err
	}
	return queryRow(ctx, tx, lockEpochsSQL, ws).Scan(&n)
}
