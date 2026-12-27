package article

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAudienceScopesAreInTheStaffJSONOnlyWhenLoaded(t *testing.T) {
	var a Article
	if b, _ := json.Marshal(a); strings.Contains(string(b), "audience_scopes") {
		t.Fatalf("not loaded: %s", b)
	}
	a.scopesLoaded = true
	if b, _ := json.Marshal(a); !strings.Contains(string(b), `"audience_scopes":[]`) {
		t.Fatalf("an empty list is [] not null: %s", b)
	}
	a.readerView = true
	if b, _ := json.Marshal(a); strings.Contains(string(b), "audience_scopes") {
		t.Fatalf("a reader never sees scopes: %s", b)
	}
}
