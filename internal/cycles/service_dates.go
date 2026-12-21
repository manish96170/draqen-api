package cycles

import (
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxName        = 120
	maxDescription = 4000
)

func datesErr(path string) *FieldError {
	return &FieldError{Path: path, Code: "invalid_dates", Message: "ends_at must be after starts_at and cooldown_ends_at must not be before ends_at."}
}

// checkDates is the date rule of RULE-2 on instants that are already normalised.
func checkDates(s, e, cd time.Time) error {
	switch {
	case !e.After(s):
		return datesErr("ends_at")
	case cd.Before(e):
		return datesErr("cooldown_ends_at")
	}
	return nil
}

// cleanText trims a name or description and bounds it in characters; the empty text is nil.
func cleanText(path string, max int, v *string, trim bool) (*string, error) {
	if v == nil {
		return nil, nil
	}
	s := *v
	if trim {
		s = strings.TrimSpace(s)
	}
	if utf8.RuneCountInString(s) > max {
		return nil, &FieldError{Path: path, Code: "too_long", Message: path + " is too long."}
	}
	if s == "" {
		return nil, nil
	}
	return &s, nil
}

// createDates normalises the dates of a create request to team-local midnight (RULE-2); the cooldown defaults to ends_at plus the team's cooldown days.
func createDates(p TeamPolicy, in CreateInput) (s, e, cd time.Time, err error) {
	if in.StartsAt.IsZero() {
		return s, e, cd, &FieldError{Path: "starts_at", Code: "required", Message: "starts_at is required."}
	}
	if in.EndsAt.IsZero() {
		return s, e, cd, &FieldError{Path: "ends_at", Code: "required", Message: "ends_at is required."}
	}
	s, e = LocalMidnight(p.Location, in.StartsAt), LocalMidnight(p.Location, in.EndsAt)
	if in.CooldownEndsAt != nil {
		cd = LocalMidnight(p.Location, *in.CooldownEndsAt)
	} else {
		cd = AddLocalDays(p.Location, e, p.CooldownDays)
	}
	return s, e, cd, checkDates(s, e, cd)
}
