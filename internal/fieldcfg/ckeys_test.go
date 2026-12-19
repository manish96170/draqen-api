package fieldcfg_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
)

var fieldID = uuid.MustParse("00000000-0000-4000-8000-0000000000aa")

func ckSvc() *fieldcfg.Service {
	return svc([]fieldcfg.Row{{Field: "custom:env", RequiredMode: sp("always")}}, fieldcfg.CustomDef{ID: fieldID, Key: "env", Type: "text"})
}

func TestResolverIDAndSlug(t *testing.T) {
	e := eff(t, ckSvc())
	kr := e.KeyResolver()
	for _, ref := range []string{"env", fieldID.String()} {
		if k, ok := kr.ResolveCustomKey(context.Background(), ref); !ok || k != "env" {
			t.Errorf("%s: %q %v", ref, k, ok)
		}
	}
	if _, ok := kr.ResolveCustomKey(context.Background(), uuid.NewString()); ok {
		t.Error("unknown id resolved")
	}
}

func TestMissingCustomIDKeys(t *testing.T) {
	base := []string{"builtin:title", `"t"`, "builtin:status", `"s"`, "builtin:issue_type", `"i"`}
	st := func(kv ...string) any { return state(append(append([]string{}, base...), kv...)...) }
	id := "custom:" + fieldID.String()
	cases := map[string]struct {
		before, after any
		changed       []string
		fail          bool
	}{
		"custom.<uuid> clearing legacy empty fails": {st(), st(), []string{"custom." + fieldID.String()}, true},
		"bare uuid key fails":                       {st(), st(), []string{fieldID.String()}, true},
		"slug form fails":                           {st(), st(), []string{"custom.env"}, true},
		"unrelated update passes":                   {st(), st(), []string{}, false},
		"unrelated other field passes":              {st(), st(), []string{"title"}, false},
		"unknown uuid is strict":                    {st(), st(), []string{"custom." + uuid.NewString()}, true},
		"nil Changed is strict":                     {st(), st(), nil, true},
		"before keyed by id, clear fails":           {st(id, `"x"`), st(id, `""`), []string{}, true},
		"after keyed by id and set passes":          {st(), st(id, `"x"`), []string{"custom." + fieldID.String()}, false},
		"before keyed by slug, cleared fails":       {st("custom:env", `"x"`), st(), []string{}, true},
		"legacy empty keyed by id passes":           {st(id, `null`), st(id, `null`), []string{}, false},
	}
	for name, c := range cases {
		in := fieldcfg.RequirementInput{Workspace: ws, TeamID: team, IssueTypeID: &typ, Before: c.before, After: c.after, Changed: c.changed}
		got, err := ckSvc().Missing(bg, nil, in)
		if err != nil || (len(got) > 0) != c.fail {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}
