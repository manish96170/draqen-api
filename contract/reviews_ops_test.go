package contract

import (
	"strings"
	"testing"
)

const reviewsFile = "reviews.yaml"

func reviewOps(t *testing.T) []opRef {
	t.Helper()
	paths, _ := load(t, reviewsFile)["paths"].(map[string]any)
	var out []opRef
	for p, item := range paths {
		for _, m := range httpMethods {
			if op, ok := item.(map[string]any)[m].(map[string]any); ok {
				id, _ := op["operationId"].(string)
				out = append(out, opRef{p, m, id, op})
			}
		}
	}
	if len(out) != 39 {
		t.Fatalf("operations = %d, want 39 (F29 section 4.3)", len(out))
	}
	return out
}

func TestReviewsOperationsCarryTheExtensions(t *testing.T) {
	want := map[string]bool{"reviews": true, "review-settings": true, "review-accounts": true}
	seen := map[string]bool{}
	for _, o := range reviewOps(t) {
		where := o.method + " " + o.path
		if o.id == "" || seen[o.id] {
			t.Errorf("%s: operationId %q missing or duplicate", where, o.id)
		}
		seen[o.id] = true
		if strings.HasPrefix(o.path, "/v1") {
			t.Errorf("%s: paths are relative to the /v1 server", where)
		}
		if tags, _ := o.op["tags"].([]any); len(tags) != 1 || !want[tags[0].(string)] {
			t.Errorf("%s: tags = %v", where, o.op["tags"])
		}
		perms, _ := o.op["x-permissions"].([]any)
		if len(perms) != 1 {
			t.Errorf("%s: x-permissions = %v", where, perms)
		}
		for _, p := range perms {
			if !catalogHas(t, "permissions.merged.yaml", p.(string)) {
				t.Errorf("%s: atom %v is not in the permission catalogue", where, p)
			}
		}
		if ent, _ := o.op["x-entitlement"].(string); ent != "reviews" && ent != "reviews_ai" {
			t.Errorf("%s: x-entitlement = %v", where, o.op["x-entitlement"])
		}
		if _, ok := o.op["x-cost"].(map[string]any)["base"]; !ok {
			t.Errorf("%s: x-cost.base missing", where)
		}
		for _, bad := range []string{"x-source", "x-permission", "x-rate-cost", "x-rate-limit", "x-ndjson"} {
			if _, has := o.op[bad]; has {
				t.Errorf("%s: %s is not a canonical extension", where, bad)
			}
		}
		resp, _ := o.op["responses"].(map[string]any)
		for _, code := range []string{"401", "402", "403", "422", "429"} {
			if resp[code] == nil {
				t.Errorf("%s: response %s missing", where, code)
			}
		}
		if (o.method == "post" || o.method == "patch") && !strings.Contains(refsOf(o.op["parameters"]), "IdempotencyKey") {
			t.Errorf("%s: Idempotency-Key parameter missing", where)
		}
	}
}

func refsOf(v any) string {
	var b strings.Builder
	list, _ := v.([]any)
	for _, p := range list {
		if m, ok := p.(map[string]any); ok {
			if r, ok := m["$ref"].(string); ok {
				b.WriteString(r)
			}
		}
	}
	return b.String()
}

func TestReviewsSecretsAndBounds(t *testing.T) {
	schemas := load(t, reviewsFile)["components"].(map[string]any)["schemas"].(map[string]any)
	var names []string
	collectNames(schemas["ReviewAccount"], &names)
	for _, n := range names {
		if secretName.MatchString(n) {
			t.Errorf("ReviewAccount exposes %q", n)
		}
	}
	body := reviewOps(t)
	for _, o := range body {
		if o.id != "authorizeReviewAccount" {
			continue
		}
		rb := o.op["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
		tok := rb["properties"].(map[string]any)["token"].(map[string]any)
		if tok["writeOnly"] != true {
			t.Error("authorizeReviewAccount.token must be writeOnly")
		}
	}
	comment := schemas["Comment"].(map[string]any)["properties"].(map[string]any)["body_markdown"].(map[string]any)
	if comment["maxLength"] == nil {
		t.Error("Comment.body_markdown needs maxLength")
	}
	for _, name := range []string{"ReviewMergeRequest", "ReviewMergeResult"} {
		if schemas[name] == nil {
			t.Errorf("schema %s missing", name)
		}
	}
	if schemas["MergeRequest"] != nil || schemas["MergeResult"] != nil || schemas["Problem"] != nil {
		t.Error("a clashing or shared schema was pasted under its own name")
	}
}
