package contract

import "testing"

func TestHealthPutResponseIsTheWriteResult(t *testing.T) {
	schemas := customersSchemas(t)
	res, _ := schemas["HealthConfigWriteResult"].(map[string]any)
	if res == nil {
		t.Fatal("HealthConfigWriteResult missing")
	}
	req, _ := res["required"].([]any)
	if len(req) != 2 {
		t.Errorf("required %v, want is_enabled and version only", req)
	}
	props, _ := res["properties"].(map[string]any)
	for _, k := range []string{"is_enabled", "version", "window_days", "weights", "bands", "signal_params", "recompute_cron"} {
		if props[k] == nil {
			t.Errorf("property %s missing", k)
		}
	}
	paths, _ := load(t, customersFile)["paths"].(map[string]any)
	put := paths["/customers/health-config"].(map[string]any)["put"].(map[string]any)
	ok := put["responses"].(map[string]any)["200"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	if ok["$ref"] != "#/components/schemas/HealthConfigWriteResult" {
		t.Errorf("PUT 200 schema %v", ok)
	}
	get := paths["/customers/health-config"].(map[string]any)["get"].(map[string]any)
	g := get["responses"].(map[string]any)["200"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	if g["$ref"] != "#/components/schemas/HealthConfig" {
		t.Errorf("GET schema changed: %v", g)
	}
}
