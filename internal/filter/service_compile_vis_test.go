package filter

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

func TestZeroVisibilityIsRefused(t *testing.T) {
	c, err := compileAST(t, AST{"priority": map[string]any{"eq": 1.0}}, Visibility{})
	if !errors.Is(err, ErrNoVisibility) || c.Where != "" || c.Args != nil {
		t.Fatalf("%v %q", err, c.Where)
	}
}

// Every form of the review (and the old four) is refused at the FromComposed boundary; none of them is the guard by spelling: the
// shape grammar (tenant term plus parenthesised layers) has no place for any of them.
func TestUnconditionalFormsAreRefusedAtTheBoundary(t *testing.T) {
	var nilFn fragFn
	var nilPtr *struct{ sqlb.Fragment }
	txt := func(s string) sqlb.Fragment { return fragFn(func(*sqlb.Builder) string { return s }) }
	cases := map[string]sqlb.Fragment{
		"nil": nil, "typed nil func": nilFn, "typed nil pointer": nilPtr, "empty": txt(""), "whitespace": txt(" \t\n "),
		"TRUE": txt(" TRUE "), "1 = 1": txt("(1 = 1)"), "comment TRUE": txt("/* x */ TRUE"), "cast": txt("'t'::bool"),
		"NOT FALSE": txt("NOT FALSE"), "1=1 comment": txt("1 = 1 /* x */"), "TRUE OR": txt("TRUE OR i.id IS NOT NULL"),
		"line comment": txt("TRUE -- x"), "wrapped TRUE": txt("(TRUE)"), "tenant only": tenantFrag(testWS.String()),
		"tenant OR":      txt("(i.workspace_id = $1::uuid AND i.deleted_at IS NULL) OR TRUE"),
		"no tenant":      txt("(i.team_id = ANY($1::uuid[])) AND (i.id IS NOT NULL)"),
		"literal layer":  txt("(i.workspace_id = $1::uuid AND i.deleted_at IS NULL) AND (TRUE)"),
		"hidden comment": txt("(i.workspace_id = $1::uuid AND i.deleted_at IS NULL) AND /* ) OR (TRUE */ (i.id = $2)"),
		"stacked":        txt("(i.workspace_id = $1::uuid AND i.deleted_at IS NULL) AND (i.id = $2); DROP TABLE issues"),
	}
	for name, f := range cases {
		if _, err := compileAST(t, AST{}, Visibility{where: f}); !errors.Is(err, ErrNoVisibility) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A hand built Visibility that bypasses the constructor (same package) is still checked by Compile.
func TestCompileRechecksTheShape(t *testing.T) {
	for _, s := range []string{"TRUE", "/* x */ TRUE", "'t'::bool", "NOT FALSE", "1 = 1 /* x */", "TRUE OR i.id IS NOT NULL"} {
		v := Visibility{where: fragFn(func(*sqlb.Builder) string { return s })}
		if _, err := compileAST(t, AST{}, v); !errors.Is(err, ErrNoVisibility) {
			t.Errorf("%q: %v", s, err)
		}
	}
	other := Visibility{where: sqlb.And(tenantFrag(uuid.NewString()), layer(func(*sqlb.Builder) string { return "i.id IS NOT NULL" }))}
	if _, err := compileAST(t, AST{}, other); !errors.Is(err, ErrNoVisibility) {
		t.Errorf("another workspace: %v", err)
	}
}

func TestDenyAllCompilesToFalse(t *testing.T) {
	v, err := FromComposed(visibility.TestOnlyDeny())
	if err != nil {
		t.Fatal(err)
	}
	c, err := compileAST(t, AST{}, v)
	if err != nil || !strings.Contains(c.Where, "/*vis*/ (FALSE)") {
		t.Fatalf("%v %s", err, c.Where)
	}
}

// The predicates the real composer produced (platform/visibility golden file, issue entity) are accepted.
func TestRealComposerOutputIsAccepted(t *testing.T) {
	raw, err := os.ReadFile("../platform/visibility/testdata/golden.txt")
	if err != nil {
		t.Fatal(err)
	}
	n, entity := 0, ""
	for _, ln := range strings.Split(string(raw), "\n") {
		switch {
		case strings.HasPrefix(ln, "## "):
			entity = ln[strings.LastIndex(ln, " ")+1:]
		case entity == "issue" && strings.HasPrefix(ln, "(i.workspace_id = $1::uuid"):
			n++
			if err := checkShape(ln, []any{testWS.String()}, uuid.Nil); err != nil {
				t.Errorf("%v: %.120s", err, ln)
			}
		}
	}
	if n < 8 {
		t.Fatalf("only %d predicates read", n)
	}
}

// The constructor accepts what the platform emits for a workspace, and the result compiles with the tenant term bound to that workspace.
func TestFromComposedAcceptsWorkspacePredicate(t *testing.T) {
	v := VisibilityForTest(visibility.TestOnlyWorkspace(testWS, "i"), layer(func(*sqlb.Builder) string { return "i.id IS NOT NULL" }))
	if _, err := compileAST(t, AST{}, v); err != nil {
		t.Fatal(err)
	}
	// A tenant term with no layer group is not what the composer emits for a team scoped entity: refused.
	if _, err := FromComposed(visibility.TestOnlyWorkspace(testWS, "i")); !errors.Is(err, ErrNoVisibility) {
		t.Fatalf("tenant only: %v", err)
	}
	if v, err := FromComposed(visibility.Composed{}); err != nil || !v.deny {
		t.Fatalf("zero Composed is a safe deny: %v", err)
	}
}
