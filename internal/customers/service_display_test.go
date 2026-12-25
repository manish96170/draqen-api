package customers

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func dvals(kv map[string]string) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for k, v := range kv {
		out[k] = json.RawMessage(v)
	}
	return out
}

func appCode(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) && len(ae.Fields) > 0 {
		return ae.Fields[0].Code
	}
	return ""
}

func TestValidateDisplayPatch(t *testing.T) {
	team, label := uuid.New(), uuid.NewString()
	cases := map[string]struct {
		in   DisplayPatch
		code string
	}{
		"workspace ok": {DisplayPatch{Scope: "workspace", Values: dvals(map[string]string{KeyVisibilityMode: `"own"`, KeyHideLabelID: `"` + label + `"`, KeyShowLabels: `true`, KeyShowAssignee: `"hidden"`})}, ""},
		"team ok":      {DisplayPatch{Scope: "team", TeamID: &team, Values: dvals(map[string]string{KeyShowSLADue: `null`, KeyShowAssignee: `"names"`})}, ""},
		"team mode":    {DisplayPatch{Scope: "team", TeamID: &team, Values: dvals(map[string]string{KeyVisibilityMode: `"own"`})}, CodeTeamScopeNotSupported},
		"team label":   {DisplayPatch{Scope: "team", TeamID: &team, Values: dvals(map[string]string{KeyHideLabelID: `null`})}, CodeTeamScopeNotSupported},
		"team no id":   {DisplayPatch{Scope: "team", Values: dvals(map[string]string{KeyShowLabels: `true`})}, "required"},
		"ws with team": {DisplayPatch{Scope: "workspace", TeamID: &team, Values: dvals(map[string]string{KeyShowLabels: `true`})}, "invalid"},
		"bad scope":    {DisplayPatch{Scope: "user", Values: dvals(map[string]string{KeyShowLabels: `true`})}, "invalid"},
		"empty":        {DisplayPatch{Scope: "workspace"}, "required"},
		"unknown key":  {DisplayPatch{Scope: "workspace", Values: dvals(map[string]string{"customers.currency": `"EUR"`})}, "invalid"},
		"bool string":  {DisplayPatch{Scope: "workspace", Values: dvals(map[string]string{KeyShowLabels: `"yes"`})}, "invalid"},
		"bad assignee": {DisplayPatch{Scope: "workspace", Values: dvals(map[string]string{KeyShowAssignee: `"all"`})}, "invalid"},
		"mode null":    {DisplayPatch{Scope: "workspace", Values: dvals(map[string]string{KeyVisibilityMode: `null`})}, "invalid"},
		"mode bad":     {DisplayPatch{Scope: "workspace", Values: dvals(map[string]string{KeyVisibilityMode: `"names"`})}, "invalid"},
		"label bad":    {DisplayPatch{Scope: "workspace", Values: dvals(map[string]string{KeyHideLabelID: `"x"`})}, "invalid"},
		"label nil id": {DisplayPatch{Scope: "workspace", Values: dvals(map[string]string{KeyHideLabelID: `"` + uuid.Nil.String() + `"`})}, "invalid"},
		"label clear":  {DisplayPatch{Scope: "workspace", Values: dvals(map[string]string{KeyHideLabelID: `null`})}, ""},
	}
	for name, c := range cases {
		_, err := validateDisplayPatch(c.in)
		if got := appCode(err); got != c.code || (c.code == "") != (err == nil) {
			t.Errorf("%s: code %q err %v, want %q", name, got, err, c.code)
		}
	}
}

func TestDisplayPrecedenceAndWorkspaceOnlyKeys(t *testing.T) {
	ws, team := uuid.New(), uuid.New()
	m := &MemDisplaySettings{}
	ctx := context.Background()
	if _, err := m.SaveDisplay(ctx, nil, ws, nil, map[string]any{KeyShowLabels: true, KeyShowAssignee: "names", KeyVisibilityMode: "own"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SaveDisplay(ctx, nil, ws, &team, map[string]any{KeyShowLabels: false, KeyVisibilityMode: "org"}); err != nil {
		t.Fatal(err)
	}
	st, _ := m.LoadDisplay(ctx, nil, ws, &team, false)
	if v := st.Effective[KeyShowLabels]; v.Value != false || v.Source != DisplaySourceTeam {
		t.Errorf("team toggle %+v", v)
	}
	if v := st.Effective[KeyShowAssignee]; v.Value != "names" || v.Source != DisplaySourceWS {
		t.Errorf("assignee falls back to the workspace: %+v", v)
	}
	if v := st.Effective[KeyVisibilityMode]; v.Value != "own" || v.Source != DisplaySourceWS {
		t.Errorf("a team value of the mode must be ignored: %+v", v)
	}
	if v := st.Effective[KeyShowPriority]; v.Value != true || v.Source != SourceDefault {
		t.Errorf("default %+v", v)
	}
}

func TestDiffDisplayNoOpAndBeforeAfter(t *testing.T) {
	own := map[string]any{KeyShowLabels: true, KeyShowSLADue: false}
	b, a, names := diffDisplay(own, map[string]any{KeyShowLabels: true, KeyShowSLADue: nil, KeyShowPriority: nil})
	if len(names) != 1 || names[0] != KeyShowSLADue || b[KeyShowSLADue] != false || a[KeyShowSLADue] != nil {
		t.Fatalf("%v %v %v", names, b, a)
	}
	if _, _, n := diffDisplay(own, map[string]any{KeyShowLabels: true}); len(n) != 0 {
		t.Fatal("an unchanged value is a change")
	}
}

func TestDisplayGuards(t *testing.T) {
	s := &Service{}
	cust := reqctx.Actor{WorkspaceID: uuid.New(), MemberType: "customer"}
	if _, err := s.GetDisplaySettings(context.Background(), cust, nil); err == nil || errors.Is(err, ErrNoDisplaySettings) {
		t.Fatalf("a customer actor reached the read: %v", err)
	}
	if _, err := s.PutDisplaySettings(context.Background(), cust, DisplayPatch{}); err == nil || errors.Is(err, ErrNoDisplaySettings) {
		t.Fatalf("a customer actor reached the write: %v", err)
	}
	staff := reqctx.Actor{WorkspaceID: uuid.New(), MemberType: "internal"}
	if _, err := s.PutDisplaySettings(context.Background(), staff, DisplayPatch{}); !errors.Is(err, ErrNoDisplaySettings) {
		t.Fatalf("no port: %v", err)
	}
}
