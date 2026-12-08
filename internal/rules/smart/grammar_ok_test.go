package smart

import "testing"

func TestGrammarAccepted(t *testing.T) {
	long16 := "{{a" + repeat(".b", 15) + "}}"
	cases := []struct {
		name, tpl string
		parts     int
	}{
		{"empty", ``, 0},
		{"plain text", `hello`, 1},
		{"single expr", `{{issue.key}}`, 1},
		{"expr with spaces", `{{ issue.key }}`, 1},
		{"expr with newline and tab", "{{\n issue.key\t}}", 1},
		{"text around expr", `a {{issue.key}} b`, 3},
		{"two adjacent exprs", `{{issue.key}}{{issue.title}}`, 2},
		{"escaped open merges with text", `\{{issue.key}}`, 1},
		{"escaped open alone", `\{{`, 1},
		{"double backslash then escape", `\\{{issue.key}}`, 1},
		{"lone backslash", `a\b`, 1},
		{"stray close braces", `a }} b`, 1},
		{"single braces", `{ x }`, 1},
		{"index", `{{issue.labels[0]}}`, 1},
		{"index then name", `{{issue.assignees[1].name}}`, 1},
		{"deep path", `{{a.b.c.d.e}}`, 1},
		{"max path segments", long16, 1},
		{"filter without args", `{{issue.title|upper}}`, 1},
		{"filters with spaces", `{{ issue.title | upper | trim }}`, 1},
		{"string arg", `{{x|default:"a b"}}`, 1},
		{"number arg", `{{x|truncate:10}}`, 1},
		{"two args", `{{x|date:"YYYY-MM-DD":"Europe/Berlin"}}`, 1},
		{"bool arg", `{{x|default:true}}`, 1},
		{"close braces inside a string", `{{x|default:"}}"}}`, 1},
		{"string escapes", `{{x|default:"a\"b\\c\n"}}`, 1},
		{"negative number", `{{x|default:-5}}`, 1},
		{"float number", `{{x|default:1.5}}`, 1},
		{"underscore and digit in names", `{{issue.custom.field_1}}`, 1},
		{"eight filters", `{{x|trim|trim|trim|trim|trim|trim|trim|trim}}`, 1},
		{"100 expressions", repeat(`{{a}}`, 100), 100},
		{"unicode text", `héllo {{a}} ✓`, 3},
		{"duration", `{{x|plus_duration:"P1Y2M3DT4H5M6S"}}`, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tpl, err := Parse(c.tpl)
			if err != nil {
				t.Fatalf("%q: %v", c.tpl, err)
			}
			if len(tpl.Parts) != c.parts {
				t.Fatalf("%q: %d parts, want %d", c.tpl, len(tpl.Parts), c.parts)
			}
		})
	}
}

func TestParseKeepsPathAndFilters(t *testing.T) {
	tpl := mustParse(t, `{{ issue.assignees[1].name | default:"x" | upper }}`)
	e := tpl.Parts[0].Expr
	if PathString(e.Path) != "issue.assignees[1].name" || len(e.Filters) != 2 || e.Filters[0].Args[0].Str != "x" {
		t.Fatalf("unexpected parse: %+v", e)
	}
	if len(tpl.Hash) != 64 || tpl.Hash != mustParse(t, `{{ issue.assignees[1].name | default:"x" | upper }}`).Hash {
		t.Fatal("hash must be stable sha256 hex")
	}
}
