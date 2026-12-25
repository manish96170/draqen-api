package customers

import (
	"bytes"
	"encoding/json"
	"slices"
	"sort"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

var boolKeys = []string{KeyShowLabels, KeyShowComponents, KeyShowSLADue, KeyShowPriority, KeyShowIssueType}

// workspaceOnlyKeys exist at workspace scope only (RULE-49, D-sd-17).
var workspaceOnlyKeys = []string{KeyVisibilityMode, KeyHideLabelID}

func isNull(raw json.RawMessage) bool { return string(bytes.TrimSpace(raw)) == "null" }

func strictDecode(raw json.RawMessage, v any) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v) == nil && !dec.More()
}

// parseDisplayValue checks one value of the whitelist; a nil result clears the key at the scope. Ids are kept as their canonical string.
func parseDisplayValue(key string, raw json.RawMessage) (any, bool) {
	if isNull(raw) {
		return nil, key != KeyVisibilityMode
	}
	switch {
	case slices.Contains(boolKeys, key):
		var b bool
		return b, strictDecode(raw, &b)
	case key == KeyShowAssignee:
		var s string
		return s, strictDecode(raw, &s) && slices.Contains([]string{"names", "team", "hidden"}, s)
	case key == KeyVisibilityMode:
		var s string
		return s, strictDecode(raw, &s) && (s == "org" || s == "own")
	case key == KeyHideLabelID:
		var s string
		id, err := uuid.Parse("")
		if strictDecode(raw, &s) {
			id, err = uuid.Parse(s)
		}
		return id.String(), err == nil && id != uuid.Nil
	}
	return nil, false
}

// validateDisplayPatch checks the shape of a PUT: scope, team id, key whitelist, value types, and the workspace-only keys on a team scope (422
// team_scope_not_supported). It returns the typed values.
func validateDisplayPatch(in DisplayPatch) (map[string]any, error) {
	var f fields
	switch {
	case in.Scope == DisplayScopeWS && in.TeamID != nil:
		f.add("team_id", "invalid", "Only for the team scope.")
	case in.Scope == DisplayScopeTeam && in.TeamID == nil:
		f.add("team_id", "required", "Required for the team scope.")
	case in.Scope != DisplayScopeWS && in.Scope != DisplayScopeTeam:
		f.add("scope", "invalid", "One of workspace, team.")
	}
	if len(in.Values) == 0 {
		f.add("values", "required", "At least one setting.")
	}
	keys := make([]string, 0, len(in.Values))
	for k := range in.Values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := map[string]any{}
	var scopeErr *apperr.Error
	for _, k := range keys {
		if in.Scope == DisplayScopeTeam && slices.Contains(workspaceOnlyKeys, k) {
			scopeErr = TeamScopeNotSupported(k)
			continue
		}
		v, ok := parseDisplayValue(k, in.Values[k])
		if !ok {
			f.add("values."+k, "invalid", "Not a valid value for this setting.")
		}
		out[k] = v
	}
	if err := f.err(); err != nil {
		return nil, err
	}
	if scopeErr != nil {
		return nil, scopeErr
	}
	return out, nil
}
