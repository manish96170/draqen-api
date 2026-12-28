package views

import "github.com/manish96170/draqen-api/internal/platform/apperr"

const (
	MaxPersonal = 200
	MaxShared   = 500
	MaxPage     = 100
)

func limitOK(n int, scope Scope) error {
	max := limitFor(scope)
	if n >= max {
		return apperr.Validation(apperr.FieldError{Path: "scope", Code: "view.limit", Message: "The view limit has been reached."})
	}
	return nil
}

func limitFor(scope Scope) int {
	if scope == ScopePersonal {
		return MaxPersonal
	}
	return MaxShared
}

func pageOK(p PageRequest) error {
	if p.First < 0 || p.First > MaxPage {
		return apperr.Validation(apperr.FieldError{Path: "first", Code: "invalid", Message: "first must be between 0 and 100."})
	}
	return nil
}
