package apperr_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
)

// TestReviewMissingRenderer: an Engine without a Renderer returns *RequiredError; Wrap must give entitlement_required, not a 500.
func TestReviewMissingRenderer(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want map[string]any
	}{
		"feature":    {&entitlements.RequiredError{Feature: "rules"}, map[string]any{"feature": "rules"}},
		"wrapped":    {fmt.Errorf("handler: %w", &entitlements.RequiredError{Feature: "rules"}), map[string]any{"feature": "rules"}},
		"joined":     {errors.Join(errors.New("x"), &entitlements.RequiredError{Feature: "rules"}), map[string]any{"feature": "rules"}},
		"limit":      {&entitlements.RequiredError{Feature: "m", Key: "members.max", Limit: 5, Used: 7, HasLimit: true}, map[string]any{"feature": "m", "key": "members.max", "limit": 5.0, "used": 7.0}},
		"zero limit": {&entitlements.RequiredError{Feature: "m", Key: "m", HasLimit: true}, map[string]any{"feature": "m", "key": "m", "limit": 0.0, "used": 0.0}},
	} {
		e := apperr.Wrap(c.err)
		if e.Code != apperr.CodeEntitlementRequired || e.Status != apperr.EntitlementStatusDefault || !errors.Is(e, c.err) {
			t.Errorf("%s: %+v", name, e)
			continue
		}
		_, body := apperr.Problem(e, "r1", "")
		var m struct{ Extensions map[string]any }
		if err := json.Unmarshal(body, &m); err != nil || len(m.Extensions) != len(c.want) {
			t.Errorf("%s: %s %v", name, body, err)
			continue
		}
		for k, v := range c.want {
			if m.Extensions[k] != v {
				t.Errorf("%s: extension %s = %v, want %v", name, k, m.Extensions[k], v)
			}
		}
	}
}

func TestMissingRendererOtherErrorsStayInternal(t *testing.T) {
	var nilRE *entitlements.RequiredError
	for name, err := range map[string]error{
		"plain":     errors.New("entitlements: entitlement required: rules"),
		"typed nil": nilRE,
	} {
		if e := apperr.Wrap(err); e.Code != apperr.CodeInternal || e.Status != 500 {
			t.Errorf("%s: %+v", name, e)
		}
	}
}

func TestMissingRendererMessageHasNoUserContent(t *testing.T) {
	e := apperr.Wrap(&entitlements.RequiredError{Feature: "rules"})
	if strings.Contains(e.Message, "rules") || strings.Contains(e.MessageKey, "rules") {
		t.Fatalf("message carries the feature: %q %q", e.Message, e.MessageKey)
	}
}
