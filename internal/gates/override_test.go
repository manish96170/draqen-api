package gates_test

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/gates"
)

// F06-RULE-23: gate.override plus a 1..500 character reason passes every gate failure; anything else leaves the failures in place.
func TestRule23Override(t *testing.T) {
	long := strings.Repeat("é", 501)
	cases := map[string]struct {
		atom     bool
		reason   *string
		pass     bool
		rejected string
	}{
		"atom and reason":  {true, ptr("customer asked"), true, ""},
		"500 characters":   {true, ptr(strings.Repeat("é", 500)), true, ""},
		"501 characters":   {true, &long, false, gates.OverrideReasonInvalid},
		"empty reason":     {true, ptr(""), false, gates.OverrideReasonInvalid},
		"blank reason":     {true, ptr("   "), false, gates.OverrideReasonInvalid},
		"no atom":          {false, ptr("customer asked"), false, gates.OverrideNotPermitted},
		"no override sent": {true, nil, false, ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			l := fakeLoader{exact: edge(gate("c", "comment_required", commentCfg, 0), gate("pr", "pr_merged", prCfg, 1))}
			s := evaluator(l, fakePolicy{override: tc.atom}, gates.Deps{GitLinks: fakeLinks{}})
			ch := change()
			if tc.reason != nil {
				ch.Override = &gates.Override{Reason: *tc.reason}
			}
			out, err := s.Evaluate(bg, nil, ch)
			if err != nil {
				t.Fatal(err)
			}
			if tc.pass != (len(out.Failures) == 0) || (tc.pass && len(out.Overridden) != 2) || out.OverrideRejected != tc.rejected {
				t.Fatalf("%+v", out)
			}
			if out.CanOverride != tc.atom {
				t.Fatalf("can_override %v", out.CanOverride)
			}
		})
	}
}

func ptr(s string) *string { return &s }

// F06-RULE-24: BypassGates counts only for the importer path with the atom and an active grant; otherwise the evaluator runs in check mode.
func TestRule24ImporterBypass(t *testing.T) {
	cases := map[string]struct {
		via      string
		allowed  bool
		bypassed bool
		denied   bool
	}{
		"import with grant":       {"import", true, true, false},
		"import without grant":    {"import", false, false, true},
		"api cannot bypass":       {"api", true, false, true},
		"no bypass requested":     {"import", true, false, false},
		"rule cannot bypass":      {"rule", true, false, true},
		"ui with override atom":   {"ui", true, false, true},
		"import check mode fails": {"import", false, false, true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := evaluator(fakeLoader{exact: edge(gate("c", "comment_required", commentCfg, 0))}, fakePolicy{bypass: tc.allowed}, gates.Deps{})
			ch := change()
			ch.Via, ch.BypassGates = tc.via, name != "no bypass requested"
			out, err := s.Evaluate(bg, nil, ch)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(out.Bypassed) == 1; got != tc.bypassed || out.BypassDenied != tc.denied || (tc.bypassed == (len(out.Failures) == 1)) {
				t.Fatalf("%+v", out)
			}
		})
	}
}
