package search

import (
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/filter"
)

const MaxResults = 500

var (
	ErrQueryTooLong = errors.New("search: query exceeds 500 characters")
	ErrTooManyTerms = errors.New("search: query exceeds 12 terms")
	ErrEmptyQuery   = errors.New("search: query contains no searchable terms")
	ErrBadPageSize  = errors.New("search: invalid page size")
	ErrNoVisibility = errors.New("search: visibility composer is unavailable")
	ErrNoWorkspace  = errors.New("search: workspace is required")
)

// Request is the issue-only portion of the F07 search request. Other entity
// sections, snippets and transport are added by U13.
type Request struct {
	Query  string
	Filter filter.AST
	Quick  bool
	First  int
	TeamID *uuid.UUID // permits #123 and 123 shorthand resolution.
}

func (r Request) pageSize() (int, error) {
	if r.First < 0 || r.First > MaxResults {
		return 0, ErrBadPageSize
	}
	if r.First == 0 {
		return 50, nil
	}
	return r.First, nil
}
