package customers

import (
	"errors"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// Problem codes of the visibility settings (RULE-49, RULE-51).
const (
	CodeTeamScopeNotSupported = "team_scope_not_supported"
	CodeFilterTooExpensive    = "filter_too_expensive"
	CodeInvalidFilter         = "invalid_filter"
	CodeLabelNotFound         = "label_not_found"
	CodeInvalidSetting        = "invalid_setting"
	CodeFilterIDNotFound      = "filter_id_not_found"
)

// ErrNoFilterCompiler: a filter was sent and the service was built without the FilterCompiler port (fail closed, F07 compile entry missing).
var ErrNoFilterCompiler = errors.New("customers: the visibility filter compiler port is not configured")

// TeamScopeNotSupported is the 422 of a team-scope write of customers.visibility_mode or customers.hide_label_id (D-sd-17).
func TeamScopeNotSupported(key string) *apperr.Error {
	return fieldErr(key, CodeTeamScopeNotSupported, "This setting exists at workspace scope only.")
}

// FilterTooExpensive is the 422 of a filter whose plan estimate passes CostRefusedRows.
func FilterTooExpensive(rows int64) *apperr.Error {
	e := fieldErr("visibility_filter", CodeFilterTooExpensive, "The filter is too expensive to evaluate; narrow it.")
	e.Extensions = map[string]any{"estimated_rows": rows}
	return e
}

// LabelNotFound is the 422 of a hide label that does not exist in the workspace.
func LabelNotFound() *apperr.Error {
	return fieldErr("hide_label_id", CodeLabelNotFound, "The label does not exist.")
}

func previewRateLimited(retry time.Duration) *apperr.Error {
	e := apperr.New(apperr.CodeRateLimited, "customers.error.preview_rate_limited")
	e.Retry = retry
	return e
}

// ErrBadVisibilityJob: a visibility recompute job without a workspace, a customer or a readable payload.
var ErrBadVisibilityJob = errors.New("customers: bad visibility recompute job")

// ErrNoDisplaySettings: the service was built without the DisplaySettingsPort (the registry rows are lane A).
var ErrNoDisplaySettings = errors.New("customers: the display settings port is not configured")
