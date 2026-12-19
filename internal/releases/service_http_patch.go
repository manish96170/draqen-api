package releases

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// patchBody keeps null apart from absent: RawMessage is nil when the key is missing and "null" when it is null.
type patchBody struct {
	Name        *string         `json:"name"`
	Description json.RawMessage `json:"description"`
	StartDate   json.RawMessage `json:"start_date"`
	ReleaseDate json.RawMessage `json:"release_date"`
	State       *State          `json:"state"`
	MoveTo      json.RawMessage `json:"move_unresolved_to"`
	SortBefore  json.RawMessage `json:"sort_before_id"`
	Expected    *int            `json:"expected_version"`
}

func rawOpt[T any](path string, raw json.RawMessage) (Opt[T], error) {
	if raw == nil {
		return Opt[T]{}, nil
	}
	var v *T
	if err := json.Unmarshal(raw, &v); err != nil {
		return Opt[T]{}, apperr.Validation(apperr.FieldError{Path: path, Code: "invalid_type", Message: "The value has the wrong type."})
	}
	return Opt[T]{Set: true, Val: v}, nil
}

func readPatch(r *router.Request) (UpdateInput, error) {
	var b patchBody
	if err := r.Bind(&b); err != nil {
		return UpdateInput{}, err
	}
	exp, err := r.ExpectedVersion()
	if err != nil {
		return UpdateInput{}, err
	}
	in := UpdateInput{Expected: exp, Name: b.Name, State: b.State}
	if in.Description, err = rawOpt[string]("description", b.Description); err != nil {
		return in, err
	}
	if in.StartDate, err = rawOpt[string]("start_date", b.StartDate); err != nil {
		return in, err
	}
	if in.ReleaseDate, err = rawOpt[string]("release_date", b.ReleaseDate); err != nil {
		return in, err
	}
	if in.MoveUnresolvedTo, err = rawOpt[uuid.UUID]("move_unresolved_to", b.MoveTo); err != nil {
		return in, err
	}
	in.SortBefore, err = rawOpt[uuid.UUID]("sort_before_id", b.SortBefore)
	return in, err
}

// atomsFor lists the atoms a patch needs: version.manage for the metadata fields, release.manage for the state and the move. An empty
// patch needs version.manage (the stricter of the two reads of the contract note).
func atomsFor(in UpdateInput) []string {
	var out []string
	if in.Name != nil || in.Description.Set || in.StartDate.Set || in.ReleaseDate.Set || in.SortBefore.Set {
		out = append(out, atomVersionManage)
	}
	if in.State != nil || in.MoveUnresolvedTo.Set {
		out = append(out, atomReleaseManage)
	}
	if len(out) == 0 {
		out = append(out, atomVersionManage)
	}
	return out
}
