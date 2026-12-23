package article

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func problemOf(t *testing.T, e *apperr.Error) map[string]any {
	t.Helper()
	status, body := apperr.Problem(e, "req", "en")
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		t.Fatal(err)
	}
	if status != 409 || out["code"] != "conflict" {
		t.Fatalf("status %d code %v, want 409 with top-level code conflict", status, out["code"])
	}
	return out
}

func TestRestoreConflictCodesLiveWhereTheContractSaysTheyDo(t *testing.T) {
	if _, has := problemOf(t, kb.VersionConflict(nil))["extensions"]; has {
		t.Error("a plain stale-version conflict has no extensions")
	}
	cur := problemOf(t, kb.VersionConflict(Article{}))["extensions"].(map[string]any)
	if _, has := cur["current"]; !has || cur["code"] != nil {
		t.Errorf("a stale-version conflict for a permitted caller carries only extensions.current: %v", cur)
	}
	for want, e := range map[string]*apperr.Error{"slug_taken": kb.SlugTaken("x"), "kb.translation_exists": TranslationExists()} {
		if ext, _ := problemOf(t, e)["extensions"].(map[string]any); ext["code"] != want {
			t.Errorf("extensions.code = %v, want %s", ext["code"], want)
		}
	}
}
