package richtext

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type fixture struct {
	Name          string          `json:"name"`
	Profile       string          `json:"profile"`
	Input         json.RawMessage `json:"input"`
	Raw           string          `json:"raw"`
	WantCode      string          `json:"want_code"`
	WantPath      string          `json:"want_path"`
	WantCanonical *string         `json:"want_canonical"`
	WantText      string          `json:"want_text"`
	Mentions      []string        `json:"mentions"`
	Links         []string        `json:"links"`
	Files         []string        `json:"files"`
	Anchors       []string        `json:"anchors"`
}

func loadFixtures(t testing.TB) []fixture {
	t.Helper()
	paths, err := filepath.Glob("testdata/fixtures/*.json")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no fixtures found: %v", err)
	}
	var out []fixture
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var f fixture
		if err := json.Unmarshal(b, &f); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		out = append(out, f)
	}
	return out
}

func (f fixture) bytes() []byte {
	if f.Raw != "" {
		return []byte(f.Raw)
	}
	return f.Input
}

func profileOf(s string) Profile {
	return map[string]Profile{"issue_field": ProfileIssueField, "comment": ProfileComment, "document": ProfileDocument}[s]
}

func ids(t *testing.T, got []uuid.UUID, want []string) {
	t.Helper()
	var g []string
	for _, u := range got {
		g = append(g, u.String())
	}
	if strings.Join(g, ",") != strings.Join(want, ",") {
		t.Fatalf("ids = %v, want %v", g, want)
	}
}

func TestFixtures(t *testing.T) {
	codes := map[string]bool{}
	for _, f := range loadFixtures(t) {
		t.Run(f.Name, func(t *testing.T) {
			d, err := run(t, profileOf(f.Profile), f.bytes())
			if f.WantCode != "" {
				codes[f.WantCode] = true
				wantErr(t, err, f.WantCode, f.WantPath)
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			got := "null"
			if d.Canonical.Doc != nil {
				got = string(d.Canonical.Doc)
			}
			want := "null"
			if f.WantCanonical != nil {
				want = *f.WantCanonical
			}
			if got != want || d.Canonical.Schema != 1 {
				t.Fatalf("canonical\n got %s\nwant %s", got, want)
			}
			if d.Text != f.WantText {
				t.Fatalf("text = %q, want %q", d.Text, f.WantText)
			}
			ids(t, d.MentionUserIDs, f.Mentions)
			ids(t, d.IssueLinkIDs, f.Links)
			ids(t, d.FileIDs, f.Files)
			ids(t, d.AnchorMarkIDs, f.Anchors)
		})
	}
	for _, c := range []string{"richtext_unknown_node", "richtext_unknown_mark", "richtext_bad_attr", "richtext_too_deep", "richtext_bad_link"} {
		if !codes[c] {
			t.Errorf("no failing fixture for %s", c)
		}
	}
}
