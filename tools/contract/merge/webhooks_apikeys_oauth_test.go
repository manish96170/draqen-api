package merge

import (
	"encoding/json"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/manish96170/draqen-api/internal/gen/permcat"
)

// f19Ops returns the merged operations of webhooks-apikeys-oauth.yaml (F19-01) keyed by operationId.
func f19Ops(t *testing.T) map[string]map[string]any {
	t.Helper()
	out, err := Render("../../../contract")
	if err != nil {
		t.Fatal(err)
	}
	var idx struct {
		Operations []struct {
			ID     string `json:"operation_id"`
			Module string `json:"module"`
		} `json:"operations"`
	}
	if err := json.Unmarshal(out[FileOperations], &idx); err != nil {
		t.Fatal(err)
	}
	mine := map[string]bool{}
	for _, o := range idx.Operations {
		if o.Module == "webhooks-apikeys-oauth" {
			mine[o.ID] = true
		}
	}
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(out[FileOpenAPIYAML], &doc); err != nil {
		t.Fatal(err)
	}
	ops := map[string]map[string]any{}
	for _, item := range doc.Paths {
		for _, v := range item {
			op, ok := v.(map[string]any)
			if id, _ := op["operationId"].(string); ok && mine[id] {
				ops[id] = op
			}
		}
	}
	return ops
}

// Every F19 operation carries the canonical extensions, secrets are minted behind a 403, and the overlap with F28 has one owner.
func TestWebhooksApikeysOauthFragment(t *testing.T) {
	ops := f19Ops(t)
	if len(ops) != 42 {
		t.Fatalf("operations %d, want 42", len(ops))
	}
	slices := map[string]int{}
	for id, op := range ops {
		for _, old := range []string{"x-permission", "x-rate-cost", "x-rate-limit", "x-atom"} {
			if _, bad := op[old]; bad {
				t.Errorf("%s: legacy extension %s", id, old)
			}
		}
		perms, _ := op["x-permissions"].([]any)
		if len(perms) == 0 {
			t.Errorf("%s: x-permissions missing or empty", id)
		}
		for _, p := range perms {
			if a, _ := p.(string); a != "none" && !(permcat.Registry{}).Has(a) {
				t.Errorf("%s: unknown permission atom %v", id, p)
			}
		}
		if _, has := op["x-entitlement"]; !has {
			t.Errorf("%s: x-entitlement missing", id)
		}
		s, _ := op["x-slice"].(string)
		slices[s]++
		checkF19Secret(t, id, op)
	}
	if slices["a"] == 0 || slices["b"] == 0 || len(slices) != 2 {
		t.Errorf("slices %v: want a and b (slice c operations live in developer-platform.yaml)", slices)
	}
	for _, dup := range []string{"getOpenApi", "getApiUsage"} {
		if _, in := ops[dup]; in {
			t.Errorf("%s belongs to developer-platform.yaml", dup)
		}
	}
	out, err := Render("../../../contract")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out[FileOpenAPIYAML]), "webhooks-apikeys-oauth.yaml#") {
		t.Error("a file reference survived the merge")
	}
}

func checkF19Secret(t *testing.T, id string, op map[string]any) {
	t.Helper()
	resp, _ := op["responses"].(map[string]any)
	if op["x-mints-secret"] == true {
		if _, ok := resp["403"]; !ok {
			t.Errorf("%s: x-mints-secret without a 403", id)
		}
		if op["x-reveal-once"] != true && id != "putIncomingEndpoint" {
			t.Errorf("%s: x-mints-secret without x-reveal-once", id)
		}
	}
	if _, writes := op["x-write-envelope"]; op["x-reveal-once"] == true && !writes {
		t.Errorf("%s: reveal-once write without x-write-envelope", id)
	}
}
