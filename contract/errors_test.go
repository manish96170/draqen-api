package contract

import (
	"sort"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func TestProblemCodeIsOpenAndErrorListMatchesApperr(t *testing.T) {
	common := load(t, "common.yaml")
	if _, ok := pointer(common, "#/components/schemas/Problem/properties/code/enum"); ok {
		t.Error("Problem.code must be an open string, not an enum")
	}
	raw, ok := pointer(common, "#/components/schemas/Problem/x-error-codes")
	if !ok {
		t.Fatal("Problem lacks x-error-codes")
	}
	got := raw.(map[string]any)
	var want []string
	for _, c := range apperr.AllCodes() {
		want = append(want, string(c))
		st, ok := got[string(c)]
		if !ok {
			t.Errorf("x-error-codes lacks %s", c)
		} else if st != apperr.New(c, "").Status {
			t.Errorf("%s: contract status %v, apperr %d", c, st, apperr.New(c, "").Status)
		}
	}
	var have []string
	for k := range got {
		have = append(have, k)
	}
	sort.Strings(have)
	sort.Strings(want)
	if strings.Join(have, ",") != strings.Join(want, ",") {
		t.Errorf("code lists differ:\ncontract %v\napperr   %v", have, want)
	}
	for _, c := range []string{"key_minting_disabled", "account_banned"} {
		if _, ok := got[c]; !ok {
			t.Errorf("closed list lacks %s", c)
		}
	}
}

func TestGateFailedIsCurrentFrozenShape(t *testing.T) {
	common := load(t, "common.yaml")
	d, _ := pointer(common, "#/components/schemas/GateFailed/description")
	if s, _ := d.(string); !strings.Contains(s, "M04") {
		t.Error("GateFailed must be marked pending owner decision M04")
	}
	allOf, _ := pointer(common, "#/components/schemas/GateFailed/allOf")
	ext, ok := pointer(allOf.([]any)[1], "#/properties/extensions/properties")
	if !ok || len(ext.(map[string]any)) != 1 {
		t.Fatalf("extensions must model only gate before M04: %v", ext)
	}
	gate, _ := pointer(ext, "#/gate/properties")
	var keys []string
	for k := range gate.(map[string]any) {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if strings.Join(keys, ",") != "message,missing,rule_id" {
		t.Errorf("gate fields %v differ from apperr.GateInfo", keys)
	}
}
