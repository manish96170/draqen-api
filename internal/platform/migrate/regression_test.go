package migrate

import (
	"strings"
	"testing"
)

func TestRegressionContractAfterExpands(t *testing.T) {
	fs := map[string]string{
		"platform/20260101000000_s.sql":          up("platform", "expand", ""),
		"platform/20260102000000_c.contract.sql": up("platform", "contract", "-- +depends: platform@20260101000000\n"),
		"issues/20260301000000_x.sql":            up("issues", "expand", ""),
	}
	got, err := order(t, fs, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, " ") != "platform@20260101000000 issues@20260301000000 platform@20260102000000" {
		t.Errorf("contract interleaves with pending expands: %v", got)
	}
}

func TestRegressionOtherRoleRefused(t *testing.T) {
	if CheckRole("foreign_app", "foreign_app") == nil {
		t.Error("unapproved non-migration role accepted")
	}
}
