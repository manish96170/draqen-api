package contract

import (
	"strings"
	"testing"
)

func versionOps(t *testing.T) map[string]map[string]any {
	t.Helper()
	paths, _ := load(t, "kb.yaml")["paths"].(map[string]any)
	out := map[string]map[string]any{}
	for _, item := range paths {
		for _, m := range httpMethods {
			if op, ok := item.(map[string]any)[m].(map[string]any); ok {
				if id, _ := op["operationId"].(string); strings.HasSuffix(id, "KbVersions") || id == "getKbVersion" {
					out[id] = op
				}
			}
		}
	}
	return out
}

func TestKbVersionReadsNameTheirAnswers(t *testing.T) {
	want := map[string][]string{
		"listKbVersions": {"kb.publish or kb.read alone is not enough", "at most 100"},
		"getKbVersion":   {"404"},
		"diffKbVersions": {"kb.diff_too_large", "removed plus added"},
	}
	ops := versionOps(t)
	for id, subs := range want {
		op, ok := ops[id]
		if !ok {
			t.Errorf("%s is missing", id)
			continue
		}
		d, _ := op["description"].(string)
		for _, w := range subs {
			if !strings.Contains(d, w) {
				t.Errorf("%s: description lacks %q", id, w)
			}
		}
		resp, _ := op["responses"].(map[string]any)
		for _, code := range []string{"400", "404"} {
			if _, ok := resp[code]; !ok {
				t.Errorf("%s must declare %s", id, code)
			}
		}
	}
	diff := ops["diffKbVersions"]
	if _, ok := diff["responses"].(map[string]any)["422"]; !ok {
		t.Error("diffKbVersions must declare 422")
	}
	if c, _ := diff["x-cost"].(map[string]any); c["base"] != 5 {
		t.Errorf("diffKbVersions x-cost = %v, want base 5", c)
	}
	for _, p := range diff["parameters"].([]any) {
		if m, _ := p.(map[string]any); m["name"] == "from" || m["name"] == "to" {
			if sc := m["schema"].(map[string]any); sc["minimum"] != 1 {
				t.Errorf("%v minimum = %v", m["name"], sc["minimum"])
			}
		}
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
