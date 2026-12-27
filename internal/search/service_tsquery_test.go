package search

import (
	"strings"
	"testing"
)

func TestBuildTSQueryPrefixAndHostileInput(t *testing.T) {
	q, err := BuildTSQuery(`Alpha ' & | ! \\ beta`, true)
	if err != nil {
		t.Fatal(err)
	}
	if q.Text != "'alpha' & 'beta':*" {
		t.Fatalf("Text = %q", q.Text)
	}
	for _, forbidden := range []string{";", "--", "\\", "|", "!"} {
		if strings.Contains(q.Text, forbidden) {
			t.Fatalf("unsafe tsquery %q", q.Text)
		}
	}
}

func TestBuildTSQueryTrailingSpaceDisablesNormalPrefix(t *testing.T) {
	q, err := BuildTSQuery("alpha beta ", false)
	if err != nil {
		t.Fatal(err)
	}
	if q.Text != "'alpha' & 'beta'" {
		t.Fatalf("Text = %q", q.Text)
	}
}

func TestBuildTSQueryLimits(t *testing.T) {
	if _, err := BuildTSQuery(strings.Repeat("x", 501), false); err != ErrQueryTooLong {
		t.Fatalf("long error = %v", err)
	}
	if _, err := BuildTSQuery("a b c d e f g h i j k l m", false); err != ErrTooManyTerms {
		t.Fatalf("terms error = %v", err)
	}
}
