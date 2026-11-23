package config

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Bump increments config_epochs.<kind>_epoch (fields,workflow,terminology,settings,branding,regional,roles,rules).
func Bump(ctx context.Context, tx db.Tx, ws uuid.UUID, kind string) error {
	panic("config: not implemented (F00-U21)")
}
