package apperr

import (
	"context"
	"errors"
	"regexp"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

var stableName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

var (
	constraintMu sync.RWMutex
	constraints  = map[string]string{}
)

// RegisterConstraint maps a database constraint name to the stable public name returned in extensions.constraint.
// Unregistered constraints are never exposed. Call it from package init.
func RegisterConstraint(dbName, publicName string) {
	if !stableName.MatchString(publicName) {
		panic("apperr: invalid public constraint name " + publicName)
	}
	constraintMu.Lock()
	constraints[dbName] = publicName
	constraintMu.Unlock()
}

func publicConstraint(dbName string) (string, bool) {
	constraintMu.RLock()
	defer constraintMu.RUnlock()
	n, ok := constraints[dbName]
	return n, ok
}

// Wrap maps pgx, SQLSTATE and context errors to codes (F00 8.16). An *Error passes through unchanged. SQL text, detail and messages
// of the driver never reach the client; 42501 carries Params["alarm"]="rls_violation" for the logger.
func Wrap(err error) *Error {
	if err == nil {
		return nil
	}
	var ae *Error
	if errors.As(err, &ae) {
		return ae
	}
	if e, ok := fromRequired(err); ok {
		return e
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return wrapPg(pg, err)
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return cause(New(CodeServiceUnavailable, ""), err)
	}
	return cause(New(CodeInternal, ""), err)
}

func cause(e *Error, err error) *Error {
	e.Cause = err
	return e
}

func wrapPg(pg *pgconn.PgError, err error) *Error {
	switch pg.Code {
	case "23505":
		e := cause(New(CodeConflict, ""), err)
		if n, ok := publicConstraint(pg.ConstraintName); ok {
			_ = e.ext("constraint", n)
		}
		return e
	case "23503", "23514":
		e := cause(New(CodeValidationFailed, ""), err)
		e.Status = 422
		return e
	case "40001", "40P01", "55P03":
		e := cause(New(CodeServiceUnavailable, ""), err)
		e.Retry = time.Second
		return e
	case "57014":
		return cause(New(CodeServiceUnavailable, ""), err)
	case "42501":
		e := cause(New(CodeInternal, "", "alarm", "rls_violation"), err)
		return e
	}
	return cause(New(CodeInternal, ""), err)
}
