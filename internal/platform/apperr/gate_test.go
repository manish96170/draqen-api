package apperr

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

// TestGateBodyMatchesSchema checks the GateFailed schema of F00 section 4: code const, extensions.gate required keys and types.
func TestGateBodyMatchesSchema(t *testing.T) {
	rule := uuid.New()
	for name, g := range map[string]GateInfo{
		"with missing": {RuleID: rule, Message: "m", Missing: []Missing{{"a", "required"}, {"b", "invalid"}}},
		"no missing":   {RuleID: rule, Message: "m"},
	} {
		status, body := Problem(Gate(g), "r", "")
		var p struct {
			Code       string `json:"code"`
			Status     int    `json:"status"`
			Extensions struct {
				Gate map[string]json.RawMessage `json:"gate"`
			} `json:"extensions"`
		}
		if err := json.Unmarshal(body, &p); err != nil {
			t.Fatal(err)
		}
		if status != 422 || p.Status != 422 || p.Code != "gate_failed" {
			t.Fatalf("%s: %d %s", name, status, body)
		}
		var id uuid.UUID
		var msg string
		var missing []map[string]string
		if json.Unmarshal(p.Extensions.Gate["rule_id"], &id) != nil || id != rule ||
			json.Unmarshal(p.Extensions.Gate["message"], &msg) != nil ||
			json.Unmarshal(p.Extensions.Gate["missing"], &missing) != nil || missing == nil {
			t.Fatalf("%s: gate object violates schema: %s", name, body)
		}
		for _, m := range missing {
			if m["field"] == "" || m["reason"] == "" || len(m) != 2 {
				t.Fatalf("%s: bad missing item %v", name, m)
			}
		}
	}
}
