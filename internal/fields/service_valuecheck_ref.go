package fields

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/google/uuid"
)

func checkSelectValue(ctx context.Context, facts ValueFacts, path string, v Value, raw json.RawMessage) error {
	var s string
	id, err := uuid.Parse("")
	if json.Unmarshal(raw, &s) == nil {
		id, err = uuid.Parse(s)
	}
	if err != nil || id == uuid.Nil {
		return invalid(path, "invalid_uuid", "Expected an option id.")
	}
	exists, archived, err := facts.OptionState(ctx, v.FieldID, id)
	if err != nil {
		return err
	}
	if !exists {
		return invalid(path, "unknown_reference", "The option does not exist.")
	}
	if archived && !sameValue(raw, v.Previous) {
		return invalid(path, "invalid", "The option is archived and cannot be newly chosen.")
	}
	return nil
}

func checkUserValue(ctx context.Context, facts ValueFacts, path string, c Config, raw json.RawMessage) error {
	var s string
	id, err := uuid.Parse("")
	if json.Unmarshal(raw, &s) == nil {
		id, err = uuid.Parse(s)
	}
	if err != nil || id == uuid.Nil {
		return invalid(path, "invalid_uuid", "Expected a user id.")
	}
	u := c.User
	if u == nil {
		return invalid(path, "invalid", "The field has no user configuration.")
	}
	ok, err := facts.UserAllowed(ctx, id, *u)
	if err != nil {
		return err
	}
	if !ok {
		return invalid(path, "unknown_reference", "The user is not allowed for this field.")
	}
	return nil
}

func sameValue(a, b json.RawMessage) bool {
	return len(b) > 0 && bytes.Equal(bytes.TrimSpace(a), bytes.TrimSpace(b))
}
