package fieldshttp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
)

var groups = []string{"people", "classification", "planning", "effort_dates", "versions_env", "custom", "customer"}

// Field is the ResolvedField of the contract.
type Field struct {
	Field                string                     `json:"field"`
	Kind                 string                     `json:"kind"`
	Key                  string                     `json:"key"`
	Type                 string                     `json:"type"`
	Label                string                     `json:"label"`
	Help                 string                     `json:"help"`
	Visible              bool                       `json:"visible"`
	Editable             bool                       `json:"editable"`
	RequiredAlways       bool                       `json:"required_always"`
	RequiredOnCreate     bool                       `json:"required_on_create"`
	RequiredOnTransition fieldcfg.TransitionTargets `json:"required_on_transition"`
	GroupKey             *string                    `json:"group_key"`
	SortKey              *string                    `json:"sort_key"`
	Placement            map[string]bool            `json:"placement"`
	DefaultKind          string                     `json:"default_kind"`
	Options              []Option                   `json:"options,omitempty"`
	Archived             bool                       `json:"archived"`
}

// Config is the ResolvedConfig of the contract.
type Config struct {
	TeamID      uuid.UUID                  `json:"team_id"`
	IssueTypeID *uuid.UUID                 `json:"issue_type_id"`
	FieldsEpoch int64                      `json:"fields_epoch"`
	ETag        string                     `json:"etag"`
	Groups      []string                   `json:"groups"`
	Items       []Field                    `json:"items"`
	Defaults    map[string]json.RawMessage `json:"defaults,omitempty"`
}

// seal sets the etag: the folded content hash plus a hash of what this caller sees, so a body is never validated by an etag minted for
// another role, member type or language (RULE-52: it changes only with the folded content or the caller's view of it, never with the workspace epoch).
func (c *Config) seal(folded string) error {
	view := *c
	view.ETag, view.FieldsEpoch = "", 0 // fields_epoch is workspace wide: an unrelated bump must not change this etag
	raw, err := json.Marshal(view)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	c.ETag = folded + "." + hex.EncodeToString(sum[:8])
	return nil
}

// Header is the HTTP form of the etag.
func (c *Config) Header() string { return `W/"` + c.ETag + `"` }
