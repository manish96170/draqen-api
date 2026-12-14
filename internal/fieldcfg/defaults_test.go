package fieldcfg_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
)

func TestDefaults(t *testing.T) {
	rows := []fieldcfg.Row{
		{Field: "custom:st", IsVisible: bp(true), DefaultKind: sp("static"), DefaultValue: json.RawMessage(`"opt"`)},
		{Field: "custom:hid", DefaultKind: sp("static"), DefaultValue: json.RawMessage(`"x"`)},
		{Field: "custom:cleared", IsVisible: bp(true), DefaultKind: sp("static"), DefaultValue: json.RawMessage(`"x"`)},
		{Field: "custom:cleared", Team: &team, DefaultKind: sp("none")},
		{Field: "custom:me", IsVisible: bp(true), DefaultKind: sp("current_user")},
		{Field: "custom:txt", IsVisible: bp(true), DefaultKind: sp("current_user")},
		{Field: "custom:owner", IsVisible: bp(true), DefaultKind: sp("role_default")},
		{Field: "custom:tm", IsVisible: bp(true), DefaultKind: sp("team_default")},
		{Field: "custom:arch", IsVisible: bp(true), DefaultKind: sp("static"), DefaultValue: json.RawMessage(`"x"`)},
	}
	defs := []fieldcfg.CustomDef{{Key: "st", Type: "select"}, {Key: "hid", Type: "select"}, {Key: "cleared", Type: "select"}, {Key: "me", Type: "user"},
		{Key: "txt", Type: "text"}, {Key: "owner", Type: "user"}, {Key: "tm", Type: "user"}, {Key: "arch", Type: "text", Archived: true}}
	uid := uuid.MustParse("00000000-0000-4000-8000-000000000099")
	got, err := svc(rows, defs...).Defaults(bg, nil, fieldcfg.DefaultsInput{Workspace: ws, TeamID: team, IssueTypeID: &typ, UserID: uid})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"custom:st": `"opt"`, "custom:me": `"` + uid.String() + `"`, "custom:owner": `"role_default"`}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for k, v := range want {
		if string(got[k]) != v {
			t.Errorf("%s = %s want %s", k, got[k], v)
		}
	}
	s := svc(rows, defs...)
	s.Seeds = nil
	if got, _ = s.Defaults(bg, nil, fieldcfg.DefaultsInput{Workspace: ws, TeamID: team, UserID: uid}); got["custom:owner"] != nil {
		t.Error("no seed source omits role defaults")
	}
}
