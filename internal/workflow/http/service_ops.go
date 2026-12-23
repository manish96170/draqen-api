package workflowhttp

import (
	"bytes"
	"encoding/json"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

// decodeOps reads the ops strictly: each op has a name and an args object, unknown keys and undecodable ops are malformed (400), a missing op name is a semantic refusal (422).
func decodeOps(raw []json.RawMessage) ([]draft.Op, error) {
	if len(raw) == 0 || len(raw) > draft.MaxOps {
		return nil, draft.Invalid(apperr.FieldError{Path: "/ops", Code: draft.CodeArgsInvalid, Message: "1 to 200 ops."})
	}
	out := make([]draft.Op, len(raw))
	for i, r := range raw {
		if err := strict(r, &out[i]); err != nil {
			return nil, apperr.Validation(apperr.FieldError{Path: "/ops/" + itoa(i), Code: draft.CodeArgsInvalid, Message: "An op needs op and args."})
		}
		if out[i].Op == "" {
			return nil, draft.Invalid(apperr.FieldError{Path: "/ops/" + itoa(i), Code: draft.CodeArgsInvalid, Message: "An op needs op and args."})
		}
	}
	return out, nil
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

func strict(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
