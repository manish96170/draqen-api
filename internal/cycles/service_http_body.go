package cycles

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

func invalid(path, code, msg string) error {
	return apperr.Validation(apperr.FieldError{Path: path, Code: code, Message: msg})
}

type createBody struct {
	TeamID         uuid.UUID  `json:"team_id"`
	Name           *string    `json:"name"`
	Description    *string    `json:"description"`
	StartsAt       time.Time  `json:"starts_at"`
	EndsAt         time.Time  `json:"ends_at"`
	CooldownEndsAt *time.Time `json:"cooldown_ends_at"`
}

func readCreate(r *router.Request) (CreateInput, error) {
	var b createBody
	if err := r.Bind(&b); err != nil {
		return CreateInput{}, err
	}
	if b.TeamID == uuid.Nil {
		return CreateInput{}, invalid("team_id", "required", "team_id is required.")
	}
	return CreateInput(b), nil
}

// patchBody keeps null apart from absent: RawMessage is nil when the key is missing and "null" when it is null.
type patchBody struct {
	Name           json.RawMessage `json:"name"`
	Description    json.RawMessage `json:"description"`
	StartsAt       *time.Time      `json:"starts_at"`
	EndsAt         *time.Time      `json:"ends_at"`
	CooldownEndsAt *time.Time      `json:"cooldown_ends_at"`
	CapacityUnit   *CapacityUnit   `json:"capacity_unit"`
	Expected       *int            `json:"expected_version"` // read by Request.ExpectedVersion; declared so Bind accepts it
}

func rawText(path string, raw json.RawMessage) (Opt[string], error) {
	if raw == nil {
		return Opt[string]{}, nil
	}
	var v *string
	if err := json.Unmarshal(raw, &v); err != nil {
		return Opt[string]{}, invalid(path, "invalid_type", "The value has the wrong type.")
	}
	return Opt[string]{Set: true, Val: v}, nil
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
	in := UpdateInput{Expected: exp, StartsAt: b.StartsAt, EndsAt: b.EndsAt, CooldownEndsAt: b.CooldownEndsAt, CapacityUnit: b.CapacityUnit}
	if in.Name, err = rawText("name", b.Name); err != nil {
		return in, err
	}
	if in.Description, err = rawText("description", b.Description); err != nil {
		return in, err
	}
	if u := in.CapacityUnit; u != nil && *u != UnitPoints && *u != UnitHours && *u != UnitIssues {
		return in, invalid("capacity_unit", "invalid", "Unknown capacity unit.")
	}
	return in, nil
}

func listQuery(r *router.Request) (ListQuery, bool, error) {
	pg, err := r.Page()
	if err != nil {
		return ListQuery{}, false, err
	}
	var in ListQuery
	if in.TeamID, err = uuid.Parse(r.Query.Get("team_id")); err != nil {
		return in, false, invalid("team_id", "invalid_uuid", "team_id is required and must be a valid id.")
	}
	if s := r.Query.Get("state"); s != "" {
		for _, p := range strings.Split(s, ",") {
			if st := State(p); st.Valid() {
				in.States = append(in.States, st)
			} else {
				return in, false, invalid("state", "invalid", "Unknown state.")
			}
		}
	}
	in.IncludeDeleted, in.Order, in.First, in.After = r.Query.Get("include_deleted") == "true", Order(r.Query.Get("order")), askedFirst(r, pg), pg.After
	picker := r.Query.Get("fields") == "picker"
	if f := r.Query.Get("fields"); f != "" && f != "full" && !picker {
		return in, false, invalid("fields", "invalid", "fields is full or picker.")
	}
	return in, picker, nil
}
