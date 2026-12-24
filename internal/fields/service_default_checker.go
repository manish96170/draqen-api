package fields

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const sqlOptState = `-- name: FdOptState :one
SELECT archived_at IS NOT NULL FROM custom_field_options WHERE workspace_id = $1 AND field_id = $2 AND id = $3`

// DefaultChecker validates the static defaults of the field matrix with the type_config of the field (CheckValue, RULE-42). It implements
// fieldcfg.DefaultChecker. A static default of a user field is refused (use current_user or role_default): a fixed user id would outlive
// its membership and the allowed-role rule.
type DefaultChecker struct{}

var _ fieldcfg.DefaultChecker = DefaultChecker{}

type dbFacts struct {
	q  db.Querier
	ws uuid.UUID
}

func (f dbFacts) OptionState(ctx context.Context, field, option uuid.UUID) (bool, bool, error) {
	var arch bool
	err := f.q.QueryRow(ctx, sqlOptState, f.ws, field, option).Scan(&arch)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, false, nil
	}
	return err == nil, arch, err
}

func (dbFacts) UserAllowed(context.Context, uuid.UUID, UserConfig) (bool, error) { return false, nil }

func (DefaultChecker) Check(ctx context.Context, q db.Querier, ws uuid.UUID, f fieldcfg.FieldFact, raw json.RawMessage) (string, error) {
	cfg, _, err := ParseTypeConfig(f.Type, f.TypeConfig)
	if err != nil {
		return "invalid", nil
	}
	err = CheckValue(ctx, dbFacts{q, ws}, "default", Value{FieldID: f.ID, Type: f.Type, Config: cfg, Raw: raw})
	var ae *apperr.Error
	if errors.As(err, &ae) {
		if len(ae.Fields) > 0 {
			return ae.Fields[0].Code, nil
		}
		return "invalid", nil
	}
	return "", err
}

func (DefaultChecker) OptionArchived(ctx context.Context, q db.Querier, ws uuid.UUID, f fieldcfg.FieldFact, option uuid.UUID) (bool, bool, error) {
	return dbFacts{q, ws}.OptionState(ctx, f.ID, option)
}
