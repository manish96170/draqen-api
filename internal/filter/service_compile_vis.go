package filter

import (
	"reflect"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

// visMarker precedes the visibility predicate in every compiled statement (F07 RULE-1): a runtime test over the list operations asserts
// it, so a query that lost its predicate is found.
const visMarker = "/*vis*/"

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

// visSQL writes the visibility fragment into the shared allocator. A fragment that writes nothing means TRUE in sqlb; here that would be
// an unrestricted query, so it is refused, as is the literal TRUE.
func visSQL(b *sqlb.Builder, vis sqlb.Fragment) (string, error) {
	s := strings.TrimSpace(vis.Write(b))
	switch strings.ToLower(strings.Trim(s, "() \t\r\n")) {
	case "", "true", "1=1", "1 = 1":
		return "", ErrNoVisibility
	}
	return s, nil
}
