package filter

import "testing"

// F07 8.4.1: ws = { " " | "\t" | "\n" } may be empty; and_expr = unary { ( ws and_kw ws | ws1 ) unary }; or_expr = and_expr { ws or_kw ws and_expr }.
func TestQLSpacingRejected(t *testing.T) {
	for q, want := range map[string]string{
		`a(b)`:                `ql.unexpected_token 1-2`,
		`(a)b`:                `ql.unexpected_token 3-4`,
		`(a)(b)`:              `ql.unexpected_token 3-4`,
		`(a)"b"`:              `ql.unexpected_token 3-4`,
		`"a"b`:                `ql.unexpected_token 3-4`,
		`"a""b"`:              `ql.unexpected_token 3-4`,
		`priority:1(team:DQ)`: `ql.unexpected_token 10-11`,
		`priority:1"x"`:       `ql.unexpected_token 10-11`,
		`(a)-b`:               `ql.unexpected_token 3-4`,
	} {
		ds := Parse(EntityIssue, q, ParseOpts{}).Diagnostics
		if len(ds) == 0 || dump(ds[:1]) != want || ds[0].Args["reason"] != "whitespace" {
			t.Errorf("%q: got %v, want %s with reason whitespace", q, dump(ds), want)
		}
	}
}

func TestQLSpacingAccepted(t *testing.T) {
	for _, q := range []string{`a||b`, `a|| b`, `a ||b`, `a || b`, `a&&b`, `a&& b`, `a &&b`, `(a)||(b)`, `(a)&&b`, `a||(b)`, `"a"||"b"`, `"a"&&"b"`,
		`(a)or b`, `(a) OR(b)`, `"a"or"b"`, `a OR b`, `a and b`, "a\tOR\nb", `(a)`, `( a )`, `(a) b`, `a (b)`, `-(a b)`, `a -b`, `(a OR b)`, `((a))`,
		`a  b`, `assignee:(name:a) y`, `NOT (a)`, `a||-b`, `a&&-b`} {
		if ds := Parse(EntityIssue, q, ParseOpts{}).Diagnostics; len(ds) > 0 {
			t.Errorf("%q: %v", q, dump(ds))
		}
	}
	// a word keyword needs a word boundary: aorb and aandb are single words
	for q, want := range map[string]string{`aorb`: `{"search":{"contains":"aorb"}}`, `aandb`: `{"search":{"contains":"aandb"}}`, `a||b`: `{"or":[{"search":{"contains":"a"}},{"search":{"contains":"b"}}]}`,
		`a&&b`: `{"search":{"contains":"a b"}}`} {
		if got := string(Canonical(Parse(EntityIssue, q, ParseOpts{}).AST)); got != want {
			t.Errorf("%q: %s want %s", q, got, want)
		}
	}
}
