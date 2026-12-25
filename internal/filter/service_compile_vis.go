package filter

import (
	"reflect"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// visMarker precedes the visibility predicate in every compiled statement (F07 RULE-1): a runtime test over the list operations asserts
// it, so a query that lost its predicate is found.
const visMarker = "/*vis*/"

// Visibility is the only visibility input Compile accepts. It is opaque (unexported fields) and its zero value is invalid, so a caller
// cannot hand the compiler a bare fragment. The one constructor, FromComposed, takes the output of the platform composer and checks the
// SHAPE of what it wrote (see checkShape); it does not and cannot prove the predicate restricts rows. Trust boundary: the composer
// (platform/visibility) is the only source of the predicate's content; a hostile or broken composer that emits a tenant term followed by
// an always true layer is not detectable by a text check.
type Visibility struct {
	where sqlb.Fragment
	deny  bool
}

// FromComposed wraps a composer result. DenyAll becomes a FALSE predicate. Anything else must pass checkShape, otherwise the error is
// ErrNoVisibility (fail closed).
func FromComposed(c visibility.Composed) (Visibility, error) {
	if c.DenyAll {
		return Visibility{deny: true}, nil
	}
	if nilFragment(c.Where) {
		return Visibility{}, ErrNoVisibility
	}
	sql, args := sqlb.Bind(c.Where, 1)
	if strings.TrimSpace(sql) == "FALSE" { // the composer's answer for a pinned team outside the visible set
		return Visibility{deny: true}, nil
	}
	if err := checkShape(sql, args, uuid.Nil); err != nil {
		return Visibility{}, err
	}
	return Visibility{where: c.Where}, nil
}

func nilFragment(f sqlb.Fragment) bool {
	if f == nil {
		return true
	}
	switch v := reflect.ValueOf(f); v.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Func, reflect.Slice, reflect.Interface:
		return v.IsNil()
	}
	return false
}

// tenantHead is the constant part of every statement: the workspace as a bind value, live rows, and unarchived ones unless the compile
// flag says otherwise.
func tenantHead(m *emitter) string {
	out := "i.workspace_id = " + m.b.Arg(m.cc.WorkspaceID.String()) + "::uuid AND i.deleted_at IS NULL"
	if !m.cc.IncludeArchived {
		out += " AND i.archived_at IS NULL"
	}
	return out
}

// visSQL writes the visibility into the shared allocator and re-checks what was written. The zero Visibility is ErrNoVisibility.
func visSQL(m *emitter, v Visibility) (string, error) {
	if v.deny {
		return "FALSE", nil
	}
	if nilFragment(v.where) {
		return "", ErrNoVisibility
	}
	first := len(m.b.Args())
	sql := strings.TrimSpace(v.where.Write(m.b))
	args := m.b.Args()
	if err := checkShape(sql, args[first:], m.cc.WorkspaceID); err != nil {
		return "", err
	}
	return sql, nil
}
