package contract

import (
	"strings"
	"testing"
)

func TestKbVersionReadsNameTheirAnswers(t *testing.T) {
	want := map[string][]string{
		"listKbVersions": {"kb.publish or kb.read alone is not enough", "at most 100"},
		"getKbVersion":   {"404"},
		"diffKbVersions": {"kb.diff_too_large", "removed plus added"},
	}
	seen := 0
	for _, o := range kbOps(t, "kb.yaml", 44) {
		for _, w := range want[o.id] {
			seen++
			if d, _ := o.op["description"].(string); !strings.Contains(d, w) {
				t.Errorf("%s: description lacks %q", o.id, w)
			}
		}
		if o.id == "diffKbVersions" {
			if _, ok := o.op["responses"].(map[string]any)["422"]; !ok {
				t.Error("diffKbVersions must declare 422")
			}
			for _, p := range o.op["parameters"].([]any) {
				if m, _ := p.(map[string]any); m["name"] == "from" || m["name"] == "to" {
					if s := m["schema"].(map[string]any); s["minimum"] != 1 {
						t.Errorf("%v minimum = %v", m["name"], s["minimum"])
					}
				}
			}
		}
	}
	if seen != 5 {
		t.Fatalf("checked %d descriptions, want 5", seen)
	}
}

func TestKbDiffHasTheAdditiveSummaryFlag(t *testing.T) {
	s := load(t, "kb.yaml")["components"].(map[string]any)["schemas"].(map[string]any)["KbDiff"].(map[string]any)
	props := s["properties"].(map[string]any)
	if _, ok := props["summary_changed"]; !ok {
		t.Error("KbDiff.summary_changed is missing")
	}
	for _, r := range s["required"].([]any) {
		if r == "summary_changed" || r == "title_changed" {
			t.Errorf("%v must stay optional (additive)", r)
		}
	}
}
