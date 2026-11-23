package authzerr_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/authz/authzerr"
)

func TestRendererMapsToApperr(t *testing.T) {
	r := authzerr.Renderer{}
	d := authz.Decision{Reason: "no_grant"}
	cases := []struct {
		name   string
		err    error
		code   apperr.Code
		status int
		ext    string
	}{
		{"hide", r.NotFound(), apperr.CodeNotFound, http.StatusNotFound, ""},
		{"forbidden", r.Forbidden(d), apperr.CodeForbidden, http.StatusForbidden, ""},
		{"explained", r.ForbiddenExplained(d), apperr.CodeForbidden, http.StatusForbidden, "why"},
		{"entitlement", r.EntitlementRequired("custom_roles"), apperr.CodeEntitlementRequired, http.StatusForbidden, "feature"},
		{"setting", r.SettingDisabled("rules.leads_can_manage"), apperr.CodeSettingDisabled, http.StatusForbidden, "setting"},
	}
	for _, c := range cases {
		var ae *apperr.Error
		if !errors.As(c.err, &ae) || ae.Code != c.code || (ae.Status != 0 && ae.Status != c.status) {
			t.Errorf("%s: %+v", c.name, c.err)
			continue
		}
		if _, ok := ae.Extensions[c.ext]; c.ext != "" && !ok {
			t.Errorf("%s: missing extensions.%s", c.name, c.ext)
		}
		if c.ext == "" && len(ae.Extensions) != 0 {
			t.Errorf("%s: unexpected extensions %v", c.name, ae.Extensions)
		}
	}
	if _, ok := r.Forbidden(d).(*apperr.Error).Extensions["why"]; ok {
		t.Error("generic 403 must not carry why")
	}
}
