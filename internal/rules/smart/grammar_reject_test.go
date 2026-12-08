package smart

import "testing"

type rejectCase struct{ name, tpl, code string }

func runRejectCases(t *testing.T, cases []rejectCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse(c.tpl)
			if got := codeOf(err); got != c.code {
				t.Fatalf("%.40q: code %q, want %q (%v)", c.tpl, got, c.code, err)
			}
		})
	}
}

func TestGrammarRejected(t *testing.T) {
	runRejectCases(t, []rejectCase{
		{"unterminated open", `{{`, CodeSyntax},
		{"unterminated expr", `{{issue.key`, CodeSyntax},
		{"empty expr", `{{}}`, CodeSyntax},
		{"blank expr", `{{ }}`, CodeSyntax},
		{"leading dot", `{{.x}}`, CodeSyntax},
		{"double dot", `{{a..b}}`, CodeSyntax},
		{"trailing dot", `{{a.}}`, CodeSyntax},
		{"space after dot", `{{a. b}}`, CodeSyntax},
		{"space before dot", `{{a .b}}`, CodeSyntax},
		{"space before index", `{{a [0]}}`, CodeSyntax},
		{"space in index", `{{a[ 0]}}`, CodeSyntax},
		{"empty index", `{{a[]}}`, CodeSyntax},
		{"negative index", `{{a[-1]}}`, CodeSyntax},
		{"fractional index", `{{a[1.5]}}`, CodeSyntax},
		{"index too many digits", `{{a[12345]}}`, CodeSyntax},
		{"unclosed index", `{{a[0}}`, CodeSyntax},
		{"empty filter", `{{a|}}`, CodeSyntax},
		{"filter is a number", `{{a|1}}`, CodeSyntax},
		{"unknown filter", `{{a|nope}}`, CodeUnknownFilter},
		{"missing argument", `{{a|default}}`, CodeSyntax},
		{"extra argument", `{{a|upper:"x"}}`, CodeSyntax},
		{"too many arguments", `{{a|default:"x":"y"}}`, CodeSyntax},
		{"space before colon", `{{a|default :"x"}}`, CodeSyntax},
		{"space after colon", `{{a|default: "x"}}`, CodeSyntax},
		{"unterminated string", `{{a|default:"x}}`, CodeSyntax},
		{"bad string escape", `{{a|default:"\q"}}`, CodeSyntax},
		{"bare word argument", `{{a|default:bare}}`, CodeSyntax},
		{"exponent number", `{{a|default:1e5}}`, CodeSyntax},
		{"two names", `{{a b}}`, CodeSyntax},
		{"single close brace", `{{a}`, CodeSyntax},
		{"triple brace", `{{{a}}}`, CodeSyntax},
		{"string where name expected", `{{ "str" }}`, CodeSyntax},
		{"bare minus", `{{a|default:-}}`, CodeSyntax},
	})
}

func TestGrammarRejectedArgsAndLimits(t *testing.T) {
	over := repeat("a", 8193)
	runRejectCases(t, []rejectCase{
		{"truncate negative", `{{a|truncate:-1}}`, CodeSyntax},
		{"truncate fractional", `{{a|truncate:1.5}}`, CodeSyntax},
		{"truncate string", `{{a|truncate:"x"}}`, CodeSyntax},
		{"join number", `{{a|join:5}}`, CodeSyntax},
		{"unknown time zone", `{{a|date:"YYYY":"Mars/Base"}}`, CodeSyntax},
		{"empty time zone", `{{a|date:"YYYY":""}}`, CodeSyntax},
		{"duration without P", `{{a|plus_duration:"2H"}}`, CodeSyntax},
		{"empty duration", `{{a|plus_duration:"PT"}}`, CodeSyntax},
		{"duplicate duration part", `{{a|plus_duration:"P1Y1Y"}}`, CodeSyntax},
		{"duration part too large", `{{a|plus_duration:"PT999999H"}}`, CodeSyntax},
		{"invalid UTF-8", "a\xffb", CodeSyntax},
		{"template over 8 KB", over, CodeLimit},
		{"101 expressions", repeat(`{{a}}`, 101), CodeLimit},
		{"nine filters", `{{x|trim|trim|trim|trim|trim|trim|trim|trim|trim}}`, CodeLimit},
		{"17 path segments", "{{a" + repeat(".b", 16) + "}}", CodeLimit},
		{"name over 64 bytes", `{{` + repeat("a", 65) + `}}`, CodeLimit},
		{"string argument over 256 bytes", `{{a|default:"` + repeat("x", 257) + `"}}`, CodeLimit},
	})
}

func TestTemplateExactly8KBParses(t *testing.T) {
	if _, err := Parse(repeat("a", 8192)); err != nil {
		t.Fatal(err)
	}
}
