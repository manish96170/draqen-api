package gates_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/gates"
)

// F06-RULE-19: pr_merged counts merged links of the kinds and providers, and with all_must_be_merged refuses while a PR is open.
func TestRule19PRMerged(t *testing.T) {
	m := func(kind, prov, state string) gates.GitLinkRef {
		return gates.GitLinkRef{Kind: kind, Provider: prov, State: state}
	}
	cases := map[string]struct {
		cfg   string
		links fakeLinks
		want  string
	}{
		"one merged":                              {`{}`, fakeLinks{merged: []gates.GitLinkRef{m("pr", "github", "merged")}}, ""},
		"none":                                    {`{}`, fakeLinks{}, gates.ReasonNoMergedPR},
		"open link does not count":                {`{}`, fakeLinks{merged: []gates.GitLinkRef{m("pr", "github", "open")}}, gates.ReasonNoMergedPR},
		"min two, one merged":                     {`{"min_merged_links":2}`, fakeLinks{merged: []gates.GitLinkRef{m("pr", "github", "merged")}}, gates.ReasonNoMergedPR},
		"min two, two merged":                     {`{"min_merged_links":2}`, fakeLinks{merged: []gates.GitLinkRef{m("pr", "github", "merged"), m("pr", "gitlab", "merged")}}, ""},
		"kind filter":                             {`{"link_kinds":["mr"]}`, fakeLinks{merged: []gates.GitLinkRef{m("pr", "github", "merged")}}, gates.ReasonNoMergedPR},
		"provider filter":                         {`{"providers":["gitlab"]}`, fakeLinks{merged: []gates.GitLinkRef{m("pr", "github", "merged")}}, gates.ReasonNoMergedPR},
		"all merged, none open":                   {`{"all_must_be_merged":true}`, fakeLinks{merged: []gates.GitLinkRef{m("pr", "github", "merged")}}, ""},
		"all merged, one still open":              {`{"all_must_be_merged":true}`, fakeLinks{merged: []gates.GitLinkRef{m("pr", "github", "merged")}, open: 1}, gates.ReasonNoMergedPR},
		"unrelated open link ignored by kind":     {`{"all_must_be_merged":true,"link_kinds":["pr"]}`, fakeLinks{merged: []gates.GitLinkRef{m("pr", "github", "merged")}, links: []gates.GitLinkRef{m("branch", "github", "open")}}, ""},
		"unrelated open link ignored by provider": {`{"all_must_be_merged":true,"providers":["github"]}`, fakeLinks{merged: []gates.GitLinkRef{m("pr", "github", "merged")}, links: []gates.GitLinkRef{m("pr", "gitlab", "open")}}, ""},
		"related open link fails":                 {`{"all_must_be_merged":true,"link_kinds":["pr"]}`, fakeLinks{merged: []gates.GitLinkRef{m("pr", "github", "merged")}, links: []gates.GitLinkRef{m("pr", "github", "open")}}, gates.ReasonNoMergedPR},
		"zero minimum is invalid":                 {`{"min_merged_links":0}`, fakeLinks{}, gates.ReasonInvalid},
		"unknown provider invalid":                {`{"providers":["svn"]}`, fakeLinks{}, gates.ReasonInvalid},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := evalOne(t, gates.Deps{GitLinks: tc.links}, change(), "pr_merged", tc.cfg)
			if got := reasonOf(f); got != tc.want {
				t.Fatalf("reason %q want %q", got, tc.want)
			}
			if tc.want != "" && tc.want != gates.ReasonInvalid && f.Missing[0].Field != "pr" {
				t.Fatalf("field %q", f.Missing[0].Field)
			}
		})
	}
}
