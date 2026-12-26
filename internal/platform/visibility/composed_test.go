package visibility

import (
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

func TestZeroComposedDenies(t *testing.T) {
	var c Composed
	if !c.DenyAll() || c.OverrideCol() != "" || c.HiddenCount() != nil || len(c.Layers()) != 0 {
		t.Fatalf("%+v", c)
	}
	for name, p := range map[string]Predicate{"pred": c.Predicate(), "zero": {}, "and": c.And(lit("TRUE")), "zero-and": Predicate{}.And(lit("TRUE"))} {
		if s, _ := sqlb.Bind(p, 1); s != "FALSE" && s != "(FALSE) AND (TRUE)" {
			t.Errorf("%s: %q", name, s)
		}
	}
}

func TestEveryFieldIsUnexported(t *testing.T) {
	for _, ty := range []reflect.Type{reflect.TypeOf(Composed{}), reflect.TypeOf(Predicate{})} {
		for i := 0; i < ty.NumField(); i++ {
			if ty.Field(i).IsExported() {
				t.Errorf("%s.%s is exported", ty.Name(), ty.Field(i).Name)
			}
		}
	}
}

func TestAndKeepsComposedAsConjunct(t *testing.T) {
	c := TestOnlyWorkspace(uuid.New(), "i")
	core, _ := sqlb.Bind(c.Predicate(), 1)
	for _, h := range []string{"TRUE OR i.id IS NOT NULL", "i.id = i.id", "$2 = $2", "1=1", "TRUE"} {
		s, _ := sqlb.Bind(c.And(lit(h)), 1)
		if !strings.HasPrefix(s, "("+core+")") {
			t.Errorf("%q: composed part is not the leading conjunct: %s", h, s)
		}
		if !strings.HasSuffix(s, " AND ("+h+")") {
			t.Errorf("%q: caller part is not parenthesised: %s", h, s)
		}
	}
}

func TestAndRefusesTextThatEscapesItsParentheses(t *testing.T) {
	c := TestOnlyWorkspace(uuid.New(), "i")
	for _, h := range []string{"x UNION SELECT 1", "x union all select 1", "a, b", ") OR (TRUE", "TRUE) OR (TRUE", "x -- c", "x /* c */", "x; DROP TABLE t",
		"x = 'a", "$$x$$", "$q$x$q$", "x = E'\\'", "(x", "x INTERSECT SELECT 1", "x EXCEPT SELECT 1", "x\x00"} {
		if s, _ := sqlb.Bind(c.And(lit(h)), 1); s != "FALSE" {
			t.Errorf("%q passed: %s", h, s)
		}
	}
	for _, ok := range []string{"i.team_id = ANY($1::uuid[])", "i.a IN (1, 2)", "i.n = 'a,b -- ;'", "i.x = (SELECT 1 UNION SELECT 2)", "x = $1"} {
		if s, _ := sqlb.Bind(c.And(lit(ok)), 1); s == "FALSE" {
			t.Errorf("%q refused", ok)
		}
	}
}

func TestAndNeverWeakens(t *testing.T) {
	c := TestOnlyWorkspace(uuid.New(), "i")
	p := c.And(lit("x = 1")).And(lit("TRUE OR y")).And(nil)
	s, args := sqlb.Bind(p, 1)
	if !strings.HasPrefix(s, "(i.workspace_id = $1 AND i.deleted_at IS NULL) AND ") || len(args) != 1 {
		t.Fatalf("%s %v", s, args)
	}
	if d := TestOnlyDeny().And(lit("TRUE")); !TestOnlyDeny().DenyAll() {
		t.Fatal(d)
	} else if s, _ := sqlb.Bind(d, 1); !strings.HasPrefix(s, "(FALSE)") {
		t.Fatal(s)
	}
}

func TestLayersIsACopy(t *testing.T) {
	c := newComposed(lit("TRUE"), []Layer{L1Teams, L3Permission}, "")
	l := c.Layers()
	l[0] = L1cOrg
	if !c.HasLayer(L1Teams) || c.Layers()[0] != L1Teams {
		t.Fatal("Layers leaked its backing array")
	}
}

func TestTestOnlyConstructorsAreClosed(t *testing.T) {
	ws := uuid.New()
	for _, a := range []string{"", "i; DROP", "i OR TRUE", "I", "a.b", "i--"} {
		if !TestOnlyWorkspace(ws, a).DenyAll() {
			t.Errorf("alias %q accepted", a)
		}
	}
	if !TestOnlyWorkspace(uuid.Nil, "i").DenyAll() {
		t.Fatal("nil workspace")
	}
	s, args := sqlb.Bind(TestOnlyWorkspaceNoLevel(ws, "i").Predicate(), 1)
	if s != "i.workspace_id = $1 AND i.deleted_at IS NULL AND i.security_level_id IS NULL" || len(args) != 1 {
		t.Fatal(s)
	}
}

func TestTeamLayerMandatoryForNonOwner(t *testing.T) {
	spec, _ := DefaultRegistry().Get("issue")
	own := &ActorContext{Snap: archSnap(true)}
	non := &ActorContext{Snap: archSnap(false)}
	if teamLayerGuard(spec, own, nil) != nil || teamLayerGuard(spec, non, []Layer{L1Teams}) != nil {
		t.Fatal("owner without L1 and non-owner with L1 must pass")
	}
	if teamLayerGuard(spec, non, []Layer{L3Permission}) != ErrNoTeamLayer || teamLayerGuard(spec, nil, nil) != ErrNoTeamLayer {
		t.Fatal("non-owner without L1 must be refused")
	}
	if teamLayerGuard(spec, &ActorContext{Snap: archSnap(true), Admin: non}, nil) != ErrNoTeamLayer {
		t.Fatal("view-as never counts as owner")
	}
}

func archSnap(owner bool) *authz.ActorSnapshot { return &authz.ActorSnapshot{IsOwner: owner} }
