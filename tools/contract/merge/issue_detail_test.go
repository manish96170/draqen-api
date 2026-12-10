package merge

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// issue-detail.yaml (F05-U14) merges with the real shared components: 34 operations, all owned by module issue-detail's
// tags, none redefining a shared one; relations, duplicate and subscribers stay with issues.yaml (F04).
func TestIssueDetailFragment(t *testing.T) {
	out, err := Render("../../../contract")
	if err != nil {
		t.Fatal(err)
	}
	var ops struct {
		Operations []struct {
			ID   string `json:"operation_id"`
			Path string `json:"path"`
		} `json:"operations"`
	}
	if err := json.Unmarshal(out[FileOperations], &ops); err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, o := range ops.Operations {
		if _, dup := seen[o.ID]; dup {
			t.Fatalf("operationId %s twice", o.ID)
		}
		seen[o.ID] = o.Path
	}
	for _, id := range []string{"putIssueContent", "createComment", "presignFile", "completeFile", "createWorklog", "getIssueMarkdown", "getIssueCapabilities", "listIssueEvents"} {
		if seen[id] == "" {
			t.Errorf("%s missing from the merged operations", id)
		}
	}
	for _, id := range []string{"listRelations", "createRelation", "markDuplicate", "listSubscribers", "addSubscriber"} {
		if seen[id] != "" {
			t.Errorf("%s belongs to issues.yaml (F04), not to issue-detail", id)
		}
	}
	src, err := os.ReadFile("../../../contract/issue-detail.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(regexp.MustCompile(`(?m)^\s+operationId: `).FindAll(src, -1)); n != 34 {
		t.Errorf("issue-detail operations %d, want 34", n)
	}
	merged := string(out[FileOpenAPIYAML])
	if strings.Contains(merged, "common.yaml#") || strings.Contains(merged, "issue-detail.yaml#") {
		t.Error("a file reference survived the merge")
	}
}

// Hygiene of the paste: URL fields are https only, presigned URLs are read-only, rich text and file sizes are bounded.
func TestIssueDetailHygiene(t *testing.T) {
	b, err := os.ReadFile("../../../contract/issue-detail.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, "_url: {") || strings.Contains(line, " url: {") {
			if strings.Contains(line, "{ url: /v1 }") {
				continue
			}
			if !strings.Contains(line, "^https://") {
				t.Errorf("line %d: URL field without an https pattern: %s", i+1, strings.TrimSpace(line))
			}
		}
		if strings.Contains(line, "^https?://") {
			t.Errorf("line %d: http allowed", i+1)
		}
		if (strings.Contains(line, "  text:") || strings.Contains(line, "markdown:")) && strings.Contains(line, "type: string") && !strings.Contains(line, "maxLength") {
			t.Errorf("line %d: unbounded rich text field: %s", i+1, strings.TrimSpace(line))
		}
		if strings.Contains(line, "x-permission:") || strings.Contains(line, "x-rate") {
			t.Errorf("line %d: legacy extension", i+1)
		}
	}
	s := string(b)
	for _, want := range []string{"readOnly: true", "maximum: 104857600", "x-draqen-stability: designed"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
}
