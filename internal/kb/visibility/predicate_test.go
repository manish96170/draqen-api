package visibility_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

var (
	c1, t1 = uuid.New(), uuid.New()
	ext    = visibility.Viewer{MemberType: "customer", CustomerID: &c1, TierID: &t1}
	stub   = visibility.Viewer{MemberType: "customer"}
	staff  = visibility.Viewer{MemberType: "internal"}
	staffI = visibility.Viewer{MemberType: "internal", CanReadInternal: true}
)

func sqlOf(v visibility.Viewer) (string, []any) {
	b := &sqlb.Builder{}
	s := visibility.Apply(b, v, "a")
	return s, b.Args()
}

func TestApplyShapePerViewerClass(t *testing.T) {
	tests := []struct {
		name         string
		v            visibility.Viewer
		args         int
		scopes, intl bool
	}{
		{"anonymous", visibility.Anonymous("en"), 0, false, false},
		{"zero viewer is anonymous", visibility.Viewer{}, 0, false, false},
		{"unknown member type is anonymous", visibility.Viewer{MemberType: "app", CanReadInternal: true}, 0, false, false},
		{"customer with customer and tier", ext, 2, true, false},
		{"customer flagged kb.read.internal is still external", visibility.Viewer{MemberType: "customer", CustomerID: &c1, CanReadInternal: true}, 1, true, false},
		{"stub customer without customer or tier", stub, 0, true, false},
		{"guest", visibility.Viewer{MemberType: "guest"}, 0, true, false},
		{"internal without kb.read.internal", staff, 0, false, false},
		{"internal with kb.read.internal", staffI, 0, false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, args := sqlOf(tc.v)
			if len(args) != tc.args {
				t.Fatalf("args = %d, want %d", len(args), tc.args)
			}
			if got := strings.Contains(s, "kb_audience_scopes"); got != tc.scopes {
				t.Fatalf("scope sub-select = %v, want %v\n%s", got, tc.scopes, s)
			}
			if got := strings.Contains(s, "'internal'"); got != tc.intl {
				t.Fatalf("internal audience listed = %v, want %v\n%s", got, tc.intl, s)
			}
			if !strings.Contains(s, "a.status = 'published'") || !strings.Contains(s, "a.deleted_at IS NULL") {
				t.Fatalf("published and live terms missing\n%s", s)
			}
		})
	}
}

func TestApplyAnonymousIsPublicOnly(t *testing.T) {
	s, _ := sqlOf(visibility.Anonymous())
	if strings.Contains(s, "customers") && !strings.Contains(s, "audience = 'public'") {
		t.Fatalf("anonymous may read only public\n%s", s)
	}
	if strings.Contains(s, "'customers'") || strings.Contains(s, "'internal'") {
		t.Fatalf("anonymous predicate lists a non-public audience\n%s", s)
	}
}

func TestApplyBindsPlaceholdersOnceAndRenumbers(t *testing.T) {
	b := &sqlb.Builder{}
	b.Arg("existing")
	s := visibility.Apply(b, ext, "a")
	if strings.Contains(s, "$1") || !strings.Contains(s, "$2") || !strings.Contains(s, "$3") || strings.Contains(s, "$4") {
		t.Fatalf("placeholders must be $2 and $3 only\n%s", s)
	}
	if len(b.Args()) != 3 || b.Args()[1] != c1 || b.Args()[2] != t1 {
		t.Fatalf("args = %v", b.Args())
	}
	if strings.Count(s, "$2") < 3 {
		t.Fatalf("the customer placeholder is shared by every chain level\n%s", s)
	}
}

func TestFragmentComposesWithSqlbAndBind(t *testing.T) {
	sql, args := sqlb.Bind(sqlb.And(visibility.Article(ext, "art"), visibility.Article(staff, "art")), 4)
	if !strings.Contains(sql, "$4") || !strings.Contains(sql, "$5") || strings.Contains(sql, "$3") || strings.Contains(sql, "$6") || len(args) != 2 {
		t.Fatalf("bind from $4: args=%d\n%s", len(args), sql)
	}
}

func TestApplyCategoryAndInternalNullCategory(t *testing.T) {
	b := &sqlb.Builder{}
	s := visibility.ApplyCategory(b, staffI, "c")
	if strings.Contains(s, "a.") || !strings.Contains(s, "c.deleted_at IS NULL") {
		t.Fatalf("category predicate\n%s", s)
	}
	if a, _ := sqlOf(staff); !strings.Contains(a, "a.category_id IS NULL OR") {
		t.Fatalf("internal members read uncategorised articles\n%s", a)
	}
	if a, _ := sqlOf(ext); strings.Contains(a, "a.category_id IS NULL") {
		t.Fatalf("uncategorised articles are internal only\n%s", a)
	}
}

func TestApplyRejectsHostileAlias(t *testing.T) {
	for _, alias := range []string{"", "a; DROP TABLE x", "a b", "A", "kbc1", "s", "a.b"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatalf("alias %q accepted", alias)
				}
			}()
			visibility.Apply(&sqlb.Builder{}, ext, alias)
		}()
	}
}
