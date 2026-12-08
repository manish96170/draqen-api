package richtext

import (
	"os"
	"testing"
)

// UPDATE_GOLDEN=1 rewrites the .md and .html files; review the diff before committing.
func TestGolden(t *testing.T) {
	update := os.Getenv("UPDATE_GOLDEN") == "1"
	for base, d := range goldenDocs(t) {
		t.Run(base, func(t *testing.T) {
			md, err := toMarkdown(d, fakeResolver{})
			if err != nil {
				t.Fatal(err)
			}
			html, err := ToEmailHTML(d, fakeResolver{})
			if err != nil {
				t.Fatal(err)
			}
			for ext, got := range map[string]string{".md": md, ".html": html} {
				if update {
					if err := os.WriteFile(base+ext, []byte(got), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				want, err := os.ReadFile(base + ext)
				if err != nil {
					t.Fatal(err)
				}
				if string(want) != got {
					t.Errorf("%s mismatch\n--- want\n%s\n--- got\n%s", ext, want, got)
				}
			}
		})
	}
}
