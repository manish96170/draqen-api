package issueviews

import (
	"encoding/json"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

type putBody struct {
	Display         json.RawMessage `json:"display"`
	CollapsedGroups []string        `json:"collapsed_groups"`
	ExpectedVersion *int            `json:"expected_version"`
}

func readPut(r *router.Request) (PutInput, error) {
	var b putBody
	if err := r.Bind(&b); err != nil {
		return PutInput{}, err
	}
	exp, err := r.ExpectedVersion()
	if err != nil {
		return PutInput{}, err
	}
	if len(b.Display) == 0 {
		return PutInput{}, apperr.Validation(apperr.FieldError{Path: "display", Code: "required", Message: "Required."})
	}
	disp, err := ParseDisplay(b.Display, "display")
	if err != nil {
		return PutInput{}, err
	}
	if err := CheckCollapsed(b.CollapsedGroups); err != nil {
		return PutInput{}, err
	}
	return PutInput{Display: disp, CollapsedGroups: b.CollapsedGroups, Expected: exp}, nil
}
