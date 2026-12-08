package smart

import "testing"

func TestNoReEvaluation(t *testing.T) {
	env, _, p := newEnv(t)
	for _, v := range []string{`{{issue.title}}`, `\{{x}}`, `{{now|date:"YYYY"}}`, `{{`, `}}{{`} {
		p.vals["issue.payload"] = Str(v)
		for _, sink := range []Sink{SinkText, SinkHTML, SinkSlack, SinkJSON} {
			res, err := mustParse(t, `{{issue.payload}}`).Eval(env, sink)
			if err != nil || res.Text != Escape(sink, v) {
				t.Fatalf("%s %q: got %q (%v), want the value untouched by evaluation", sink, v, res.Text, err)
			}
		}
	}
}

func TestNoReEvaluationOfFilterOutput(t *testing.T) {
	env, _, p := newEnv(t)
	p.vals["issue.payload"] = Str(`{{issue.key}}`)
	res, err := mustParse(t, `{{issue.payload|upper|trim}}`).Eval(env, SinkText)
	if err != nil || res.Text != `{{ISSUE.KEY}}` {
		t.Fatalf("got %q %v", res.Text, err)
	}
	if p.calls != 1 {
		t.Fatalf("the payload must not trigger a second lookup, calls=%d", p.calls)
	}
}

func TestCommentBodyStaysLiteral(t *testing.T) {
	res, err := evalText(t, `{{trigger.comment.body}}`, SinkText)
	if err != nil || res.Text != `hi {{issue.title}} \{{x}}` {
		t.Fatalf("got %q %v", res.Text, err)
	}
}

func TestTypedPassthrough(t *testing.T) {
	cases := []struct {
		name, tpl string
		typed     bool
		native    any
	}{
		{"int", `{{issue.number}}`, true, int64(12)},
		{"float", `{{issue.estimate}}`, true, 1.5},
		{"bool", `{{issue.done}}`, true, true},
		{"uuid", `{{issue.id}}`, true, testUUID},
		{"int with default", `{{issue.number|default:1}}`, true, int64(12)},
		{"default applied", `{{issue.nothing|default:5}}`, true, int64(5)},
		{"required", `{{issue.number|required}}`, true, int64(12)},
		{"string is never native", `{{issue.key}}`, false, nil},
		{"text around", ` {{issue.number}}`, false, nil},
		{"two exprs", `{{issue.number}}{{issue.number}}`, false, nil},
		{"type-changing filter", `{{issue.number|upper}}`, false, nil},
		{"size changes type", `{{issue.labels|size}}`, false, nil},
		{"first of strings", `{{issue.labels|first}}`, false, nil},
		{"missing", `{{issue.nothing}}`, false, nil},
		{"time", `{{now}}`, false, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := evalText(t, c.tpl, SinkText)
			if err != nil || res.Typed != c.typed || res.Native != c.native {
				t.Fatalf("typed=%v native=%v (%v), want %v %v", res.Typed, res.Native, err, c.typed, c.native)
			}
		})
	}
}

func TestCacheParsesOnce(t *testing.T) {
	c := NewCache(2)
	a, err1 := c.Parse(`{{a}}`)
	b, err2 := c.Parse(`{{a}}`)
	if err1 != nil || err2 != nil || a != b || c.Len() != 1 {
		t.Fatal("same source must return the same template")
	}
	_, _ = c.Parse(`{{b}}`)
	_, _ = c.Parse(`{{c}}`)
	if c.Len() != 2 {
		t.Fatalf("cache must stay bounded, len=%d", c.Len())
	}
	if _, err := c.Parse(`{{`); err == nil || c.Len() != 2 {
		t.Fatal("errors are not cached")
	}
}
