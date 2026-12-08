package smart

import "testing"

type evalCase struct {
	name, tpl string
	sink      Sink
	want      string
}

func runEvalCases(t *testing.T, cases []evalCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sink := c.sink
			if sink == "" {
				sink = SinkText
			}
			res, err := evalText(t, c.tpl, sink)
			if err != nil || res.Text != c.want {
				t.Fatalf("%q -> %q (%v), want %q", c.tpl, res.Text, err, c.want)
			}
		})
	}
}

func TestEvalValues(t *testing.T) {
	runEvalCases(t, []evalCase{
		{"plain text", `plain`, "", "plain"},
		{"string leaf", `{{issue.key}}`, "", "DQ-12"},
		{"spaces in braces", `[{{ issue.key }}]`, "", "[DQ-12]"},
		{"escaped open", `\{{issue.key}}`, "", "{{issue.key}}"},
		{"escaped open mid text", `a\{{b`, "", "a{{b"},
		{"double backslash", `\\{{issue.key}}`, "", `\{{issue.key}}`},
		{"int", `{{issue.number}}`, "", "12"},
		{"float", `{{issue.estimate}}`, "", "1.5"},
		{"bool", `{{issue.done}}`, "", "true"},
		{"uuid", `{{issue.id}}`, "", testUUID},
		{"list index 0", `{{issue.labels[0]}}`, "", "bug"},
		{"list index 1", `{{issue.labels[1]}}`, "", "ui"},
		{"list index out of range", `x{{issue.labels[2]}}y`, "", "xy"},
		{"whole list", `{{issue.labels}}`, "", "bug, ui"},
		{"index then name", `{{issue.assignees[1].name}}`, "", "Bo"},
		{"index name filter", `{{issue.assignees[0].name | upper}}`, "", "ANA"},
		{"object is not text", `{{issue.assignees[0]}}`, "", ""},
		{"missing leaf", `x{{issue.nothing}}y`, "", "xy"},
		{"default on missing", `{{issue.nothing | default:"n/a"}}`, "", "n/a"},
		{"default on empty", `{{issue.empty|default:"e"}}`, "", "e"},
		{"default keeps a present value", `{{issue.key|default:"z"}}`, "", "DQ-12"},
		{"default number", `{{issue.nothing|default:3}}`, "", "3"},
		{"required present", `{{issue.key|required}}`, "", "DQ-12"},
		{"now", `{{now}}`, "", "2026-12-08T09:00:00Z"},
		{"lower", `{{issue.key|lower}}`, "", "dq-12"},
		{"trim", `[{{issue.padded|trim}}]`, "", "[Pad]"},
		{"truncate", `{{issue.key|truncate:2}}`, "", "DQ"},
		{"truncate zero", `{{issue.key|truncate:0}}`, "", ""},
		{"truncate counts characters", `{{actor.name|truncate:2}}`, "", "Zo"},
		{"truncate keeps a whole rune", `{{actor.name|truncate:3}}`, "", "Zoë"},
		{"join", `{{issue.labels|join:" / "}}`, "", "bug / ui"},
		{"join on a scalar", `{{issue.key|join:","}}`, "", "DQ-12"},
		{"first", `{{issue.labels|first}}`, "", "bug"},
		{"last", `{{issue.labels|last}}`, "", "ui"},
		{"size of list", `{{issue.labels|size}}`, "", "2"},
		{"size of string", `{{issue.key|size}}`, "", "5"},
		{"urlencode", `{{issue.title|urlencode}}`, "", "Fix%20%3Cb%3Elogin%3C%2Fb%3E%20%26%20more"},
		{"json list", `{{issue.labels|json}}`, "", `["bug","ui"]`},
		{"json missing is null", `{{issue.nothing|json}}`, "", "null"},
		{"json string literal in json sink", `{"t":{{issue.key|json}}}`, SinkJSON, `{"t":"DQ-12"}`},
		{"chain order", `{{issue.key|lower|upper|truncate:2}}`, "", "DQ"},
	})
}

func TestEvalDatesAndDurations(t *testing.T) {
	runEvalCases(t, []evalCase{
		{"date default zone UTC", `{{issue.due_date|date:"YYYY-MM-DD HH:mm"}}`, "", "2026-03-04 10:30"},
		{"date with zone", `{{issue.due_date|date:"HH:mm":"Asia/Kolkata"}}`, "", "16:00"},
		{"date names and literal", `{{issue.due_date|date:"[on] ddd D MMM YYYY"}}`, "", "on Wed 4 Mar 2026"},
		{"date literal T", `{{now|date:"YYYY-MM-DDTHH:mm"}}`, "", "2026-12-08T09:00"},
		{"date from a string", `{{issue.due_text|date:"DD/MM/YYYY"}}`, "", "04/03/2026"},
		{"date of a non-time", `{{issue.key|date:"YYYY"}}`, "", ""},
		{"plus hours", `{{issue.due_date|plus_duration:"PT2H"}}`, "", "2026-03-04T12:30:00Z"},
		{"plus month", `{{issue.due_date|plus_duration:"P1M"}}`, "", "2026-04-04T10:30:00Z"},
		{"plus week", `{{issue.due_date|plus_duration:"P1W"}}`, "", "2026-03-11T10:30:00Z"},
		{"plus mixed", `{{issue.due_date|plus_duration:"P1Y2M3DT4H5M6S"}}`, "", "2027-05-07T14:35:06Z"},
		{"plus then date", `{{now|plus_duration:"P1D"|date:"DD"}}`, "", "09"},
	})
}

func TestEvalDateUsesEnvZone(t *testing.T) {
	env, _, _ := newEnv(t)
	env.Zone = mustZone(t, "Europe/Berlin")
	res, err := mustParse(t, `{{now|date:"HH:mm"}}`).Eval(env, SinkText)
	if err != nil || res.Text != "10:00" {
		t.Fatalf("got %q %v", res.Text, err)
	}
}
