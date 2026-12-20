package apperr

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
)

var update = flag.Bool("update", false, "rewrite golden files")

const reqID = "req_01"

func sample(c Code) *Error {
	switch c {
	case CodeValidationFailed:
		return Validation(FieldError{Path: "title", Message: "required", Code: "required", MessageKey: "issue.error.title_required"})
	case CodeNotFound:
		return NotFound("issue")
	case CodeForbidden:
		return Forbidden(authz.Decision{Reason: "explicit_deny"})
	case CodeConflict:
		return Conflict(map[string]any{"id": "i1", "version": 4})
	case CodeGateFailed:
		return Gate(GateInfo{RuleID: uuid.MustParse("00000000-0000-4000-8000-000000000001"), Message: "Fill the required fields.",
			Missing: []Missing{{Field: "estimate", Reason: "required"}}})
	case CodeEntitlementRequired:
		return EntitlementRequired("sla")
	case CodeRateLimited:
		e := New(c, "")
		e.Retry = 1500 * time.Millisecond
		return e
	case CodeInternal:
		e := New(c, "")
		e.Cause = errors.New("secret SQL detail")
		e.Extensions = map[string]any{"leak": true}
		return e
	}
	return New(c, "")
}

func TestGoldenEveryCode(t *testing.T) {
	for _, c := range AllCodes() {
		status, body := Problem(sample(c), reqID, "en")
		if status != table[c].status {
			t.Errorf("%s: status %d, table %d", c, status, table[c].status)
		}
		path := filepath.Join("testdata", string(c)+".golden.json")
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, body, "", "  "); err != nil {
			t.Fatal(err)
		}
		pretty.WriteByte('\n')
		if *update {
			if err := os.WriteFile(path, pretty.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(want, pretty.Bytes()) {
			t.Errorf("%s: golden mismatch (%v)\n%s", c, err, pretty.String())
		}
	}
}

func TestProblemRequiredFields(t *testing.T) {
	for _, c := range AllCodes() {
		_, body := Problem(sample(c), reqID, "")
		var m map[string]any
		if err := json.Unmarshal(body, &m); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"type", "code", "message", "status", "request_id"} {
			if _, ok := m[k]; !ok {
				t.Errorf("%s: missing %s", c, k)
			}
		}
		if m["type"] != "https://draqen.dev/errors/"+string(c) || m["request_id"] != reqID {
			t.Errorf("%s: bad type/request_id %v", c, m)
		}
	}
}

func TestInternalIsGeneric(t *testing.T) {
	_, body := Problem(sample(CodeInternal), reqID, "")
	for _, bad := range []string{"secret", "leak", "fields", "extensions"} {
		if bytes.Contains(body, []byte(bad)) {
			t.Fatalf("500 body leaks %q: %s", bad, body)
		}
	}
}

func TestEntitlementPolicy(t *testing.T) {
	e := EntitlementRequired("sla")
	if s, _ := Problem(e, reqID, ""); s != 403 {
		t.Fatalf("default status %d", s)
	}
	s, body := Policy{EntitlementStatus: 402}.Render(e, reqID, "")
	var m map[string]any
	_ = json.Unmarshal(body, &m)
	if s != 402 || m["status"] != float64(402) || m["code"] != "entitlement_required" || e.Status != 403 {
		t.Fatalf("402 policy: %d %s (error status %d)", s, body, e.Status)
	}
	if s, _ := (Policy{EntitlementStatus: 402}).Render(New(CodeForbidden, ""), reqID, ""); s != 403 {
		t.Fatal("policy must only touch entitlement_required")
	}
}

func TestGenericConflictHasNoObject(t *testing.T) {
	_, body := Problem(Conflict(nil), reqID, "")
	if bytes.Contains(body, []byte("extensions")) || bytes.Contains(body, []byte("fields")) {
		t.Fatalf("generic conflict leaks: %s", body)
	}
}

func TestNewParamsAndUnknownCode(t *testing.T) {
	e := New("brand_new", "x.key", "n", 3, "odd")
	if e.Status != 500 || e.Params["n"] != 3 || len(e.Params) != 1 || e.MessageKey != "x.key" {
		t.Fatalf("%+v", e)
	}
	if status, _ := Problem(nil, reqID, ""); status != 500 {
		t.Fatal("nil error renders as 500")
	}
}

func TestPolicyKeepsBlockedEntitlementStatus(t *testing.T) {
	plain := EntitlementRequired("sla")
	blocked := func(by string) *Error {
		e := EntitlementRequired("sla")
		e.Status = 403
		e.Extensions["blocked_by"] = by
		return e
	}
	cases := []struct {
		name      string
		e         *Error
		cfg, want int
	}{
		{"upgradable, configured 402", plain, 402, 402},
		{"override-blocked, configured 402", blocked("override"), 402, 403},
		{"licence-blocked, configured 402", blocked("licence"), 402, 403},
		{"upgradable, configured 403", plain, 403, 403},
		{"override-blocked, configured 403", blocked("override"), 403, 403},
		{"licence-blocked, configured 403", blocked("licence"), 403, 403},
		{"upgradable, zero policy", plain, 0, 403},
	}
	for _, c := range cases {
		if got, _ := (Policy{EntitlementStatus: c.cfg}).Render(c.e, "req", "en"); got != c.want {
			t.Errorf("%s: status %d, want %d", c.name, got, c.want)
		}
	}
}
