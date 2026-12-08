package richtext

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const (
	fileOK, fileBad    = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	hostileUser        = "22222222-2222-4222-8222-222222222222"
	issueOK, issueEvil = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
)

// fakeResolver answers for ids 1 (well behaved), 2 (hostile) and nothing for the rest.
type fakeResolver struct{}

func (fakeResolver) UserLabel(id string) (string, bool) {
	return map[string]string{u1: "Ana Ruiz", u2: `<img src=x onerror=alert(1)> *Eve* [x](javascript:y)`}[id], id == u1 || id == u2
}

func (fakeResolver) IssueRef(id string) (string, string, bool) {
	switch id {
	case issueOK:
		return "DQ-12", "/issues/DQ-12", true
	case issueEvil:
		return "DQ-13", "javascript:alert(1)", true
	}
	return "", "", false
}

func (fakeResolver) FileURL(id string) (string, bool) {
	switch id {
	case fileOK:
		return "https://files.example.com/a.png?x=1&y=2", true
	case fileBad:
		return "data:image/svg+xml,<svg onload=alert(1)>", true
	}
	return "", false
}

func readDoc(t testing.TB, path string) Doc {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var d Doc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func goldenDocs(t testing.TB) map[string]Doc {
	t.Helper()
	paths, _ := filepath.Glob("testdata/golden/*.json")
	if len(paths) < 40 {
		t.Fatalf("want at least 40 golden documents, found %d", len(paths))
	}
	out := map[string]Doc{}
	for _, p := range paths {
		out[p[:len(p)-len(".json")]] = readDoc(t, p)
	}
	return out
}
