package kb_test

import (
	"net/http"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func TestErrorsMapToProblemCodesAndKeys(t *testing.T) {
	tests := []struct {
		name   string
		err    *apperr.Error
		status int
		code   apperr.Code
		key    string
		ext    string
		field  string
	}{
		{"slug_taken", kb.SlugTaken("x"), http.StatusConflict, apperr.CodeConflict, "kb.error.slug_taken", "slug_taken", ""},
		{"slug_reserved", kb.SlugReserved("slug", "api"), http.StatusUnprocessableEntity, apperr.CodeValidationFailed, "kb.error.slug_reserved", "", "slug"},
		{"category_cycle", kb.CategoryCycle(), http.StatusUnprocessableEntity, apperr.CodeValidationFailed, "kb.error.category_cycle", "", "parent_id"},
		{"category_depth", kb.CategoryDepth(), http.StatusUnprocessableEntity, apperr.CodeValidationFailed, "kb.error.category_depth", "", "parent_id"},
		{"category_not_empty", kb.CategoryNotEmpty(), http.StatusConflict, apperr.CodeConflict, "kb.error.category_not_empty", "kb.category_not_empty", ""},
		{"scopes_need_customers", kb.ScopesNeedCustomers(), http.StatusUnprocessableEntity, apperr.CodeValidationFailed, "kb.error.scopes_need_customers", "", "audience_scopes"},
		{"not_found", kb.NotFound("article"), http.StatusNotFound, apperr.CodeNotFound, "kb.error.not_found", "", ""},
		{"version_conflict", kb.VersionConflict(map[string]int{"version": 3}), http.StatusConflict, apperr.CodeConflict, "kb.error.version_conflict", "", ""},
	}
	for _, tc := range tests {
		e := tc.err
		if e.Code != tc.code || e.MessageKey != tc.key || e.Status != tc.status {
			t.Errorf("%s: code=%s key=%s status=%d", tc.name, e.Code, e.MessageKey, e.Status)
		}
		if tc.ext != "" && e.Extensions["code"] != tc.ext {
			t.Errorf("%s: extensions.code = %v", tc.name, e.Extensions["code"])
		}
		if tc.field != "" && (len(e.Fields) != 1 || e.Fields[0].Path != tc.field || e.Fields[0].MessageKey != tc.key) {
			t.Errorf("%s: fields = %+v", tc.name, e.Fields)
		}
	}
	if kb.VersionConflict(1).Extensions["current"] == nil {
		t.Error("version conflict must carry the current object")
	}
}
