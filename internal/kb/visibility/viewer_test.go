package visibility_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func TestFromActor(t *testing.T) {
	cust, tier, u := uuid.New(), uuid.New(), uuid.New()
	v := visibility.FromActor(reqctx.Actor{UserID: u, MemberType: "customer", CustomerID: cust}, &tier, true, []string{"de", "en", "fr"})
	if v.CanReadInternal || v.CustomerID == nil || *v.CustomerID != cust || v.TierID != &tier || len(v.Languages) != 3 || v.UserID != u {
		t.Fatalf("customer viewer: %+v", v)
	}
	if v = visibility.FromActor(reqctx.Actor{MemberType: "guest"}, nil, false, nil); v.CustomerID != nil || v.TierID != nil || v.MemberType != "guest" {
		t.Fatalf("stub viewer: %+v", v)
	}
	if v = visibility.FromActor(reqctx.Actor{MemberType: "internal", CustomerID: cust}, &tier, true, nil); !v.CanReadInternal || v.CustomerID != nil || v.TierID != nil {
		t.Fatalf("internal viewer carries no customer or tier: %+v", v)
	}
	if v = visibility.FromActor(reqctx.Actor{MemberType: "internal"}, nil, false, nil); v.CanSeeInternal() {
		t.Fatal("internal without kb.read.internal must not see internal")
	}
}

func TestReaderLanguagesRule27(t *testing.T) {
	tests := []struct {
		exp, user, def string
		want           string
	}{
		{"de", "fr", "en", "de,fr,en"},
		{"", "fr", "en", "fr,en"},
		{"en", "fr", "en", "en,fr"},
		{"de", "de", "en", "de,en"},
		{"", "", "en", "en"},
		{"", "", "", ""},
	}
	for _, tc := range tests {
		got := visibility.ReaderLanguages(tc.exp, tc.user, tc.def)
		if strings.Join(got, ",") != tc.want || len(got) > visibility.MaxReaderLanguages {
			t.Errorf("ReaderLanguages(%q,%q,%q) = %v, want %s", tc.exp, tc.user, tc.def, got, tc.want)
		}
	}
}

func TestSearchLanguagesRule19(t *testing.T) {
	tests := []struct {
		req, user, def string
		want           string
	}{
		{"de", "fr", "en", "de,en"},
		{"", "fr", "en", "fr,en"},
		{"en", "fr", "en", "en"},
		{"", "", "en", "en"},
		{"", "", "", ""},
	}
	for _, tc := range tests {
		got := visibility.SearchLanguages(tc.req, tc.user, tc.def)
		if strings.Join(got, ",") != tc.want || len(got) > visibility.MaxSearchLanguages {
			t.Errorf("SearchLanguages(%q,%q,%q) = %v, want %s", tc.req, tc.user, tc.def, got, tc.want)
		}
	}
	if got := visibility.Anonymous("en", "de", "fr", "en").Languages; len(got) != 3 {
		t.Errorf("Anonymous languages = %v", got)
	}
}

func TestPresentIdsFailClosed(t *testing.T) {
	zero := uuid.Nil
	for name, v := range map[string]visibility.Viewer{
		"tier without customer": {MemberType: "customer", TierID: &t1},
		"zero customer":         {MemberType: "customer", CustomerID: &zero, TierID: &t1},
		"zero tier":             {MemberType: "customer", CustomerID: &c1, TierID: &zero},
	} {
		_, args := sqlOf(v)
		want := 1
		if name != "zero tier" {
			want = 0
		}
		if len(args) != want {
			t.Errorf("%s: args = %d, want %d", name, len(args), want)
		}
	}
	if v := visibility.FromActor(reqctx.Actor{MemberType: "customer"}, &t1, false, nil); v.TierID != nil {
		t.Error("tier without customer must be dropped")
	}
}
