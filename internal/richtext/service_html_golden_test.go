package richtext

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const kbDir = "testdata/kbhtml"

func kbOptions(name string) HTMLOptions {
	o := HTMLOptions{Profile: HTMLKBPublic, FileURL: kbFileURL}
	if strings.HasSuffix(name, "__internal") {
		o.Profile = HTMLKBInternal
		o.UserLabel = kbUserLabel
		o.IssueKey = kbIssueKey
	}
	return o
}

func kbFileURL(id string) (string, bool) {
	switch id {
	case u1:
		return "https://files.example.com/a.png?x=1&y=2", true
	case u2:
		return "data:image/svg+xml,<svg onload=alert(1)>", true
	}
	return "", false
}

func kbUserLabel(id string) (string, bool) {
	switch id {
	case u1:
		return "Ana Ruiz", true
	case u2:
		return `<img src=x onerror=alert(1)> *Eve* [x](javascript:y)`, true
	}
	return "", false
}

func kbIssueKey(id string) (string, bool) {
	if id == u1 {
		return "DQ-12", true
	}
	return `<b onclick=x>DQ-13</b>`, id == u2
}

func renderFixture(t *testing.T, name string, in []byte) string {
	t.Helper()
	var d Doc
	if err := jsonUnmarshal(in, &d); err != nil {
		t.Fatal(err)
	}
	out, err := ToHTML(d, kbOptions(name))
	if err != nil {
		var ve ValidationError
		if asValidation(err, &ve) {
			return "ERROR " + ve.Code + "\n"
		}
		t.Fatal(err)
	}
	return out + "\n"
}

// UPDATE_GOLDEN=1 rewrites the .html files; review the diff before committing.
func TestToHTMLGolden(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(kbDir, "*.json"))
	if len(files) < 40 {
		t.Fatalf("only %d fixtures", len(files))
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		t.Run(name, func(t *testing.T) {
			in, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			got := renderFixture(t, name, in)
			golden := strings.TrimSuffix(f, ".json") + ".html"
			if os.Getenv("UPDATE_GOLDEN") == "1" {
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if string(want) != got {
				t.Errorf("mismatch\n--- want\n%s\n--- got\n%s", want, got)
			}
		})
	}
}

func readKB(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(kbDir, name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}
