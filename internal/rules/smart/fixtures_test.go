package smart

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

const testUUID = "123e4567-e89b-12d3-a456-426614174000"

var t0 = time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)

// mapProvider serves fixtures by the dotted name prefix. onLookup lets a test spend time on the fake clock.
type mapProvider struct {
	vals     map[string]Value
	onLookup func()
	calls    int
	fail     string
}

func (p *mapProvider) Lookup(_ context.Context, path []Seg) (Value, bool, error) {
	p.calls++
	if p.onLookup != nil {
		p.onLookup()
	}
	k := PathString(path)
	if k == p.fail {
		return Value{}, false, errors.New("backend down")
	}
	v, ok := p.vals[k]
	return v, ok, nil
}

func fixtures() map[string]Value {
	due := time.Date(2026, 3, 4, 10, 30, 0, 0, time.UTC)
	return map[string]Value{
		"issue.title":            Str("Fix <b>login</b> & more"),
		"issue.key":              Str("DQ-12"),
		"issue.number":           Int(12),
		"issue.estimate":         Float(1.5),
		"issue.done":             Bool(true),
		"issue.id":               UUID(testUUID),
		"issue.padded":           Str("  Pad  "),
		"issue.empty":            Str(""),
		"issue.labels":           List(Str("bug"), Str("ui")),
		"issue.assignees":        List(Object(map[string]Value{"name": Str("Ana")}), Object(map[string]Value{"name": Str("Bo")})),
		"issue.due_date":         Time(due),
		"issue.due_text":         Str("2026-03-04"),
		"issue.description_text": Str("secret plan").WithTaint(Internal),
		"issue.internal_list":    List(Str("a"), Str("b")).WithTaint(Internal),
		"issue.internal_num":     Int(7).WithTaint(Internal),
		"trigger.comment.body":   Str(`hi {{issue.title}} \{{x}}`).WithTaint(Internal),
		"vars.items":             List(Object(map[string]Value{"open": Str("o"), "hidden": Str("h").WithTaint(Internal)})),
		"vars.tainted_items":     List(Object(map[string]Value{"child": Str("c")})).WithTaint(Internal),
		"issue.internal_time":    Time(due).WithTaint(Internal),
		"actor.name":             Str("Zoë"),
		"now":                    Time(t0),
	}
}

func newEnv(t *testing.T) (*Env, *clock.FakeClock, *mapProvider) {
	t.Helper()
	fc := clock.Fake(t0)
	p := &mapProvider{vals: fixtures()}
	return &Env{Provider: p, Budget: NewBudget(fc)}, fc, p
}

func mustParse(t *testing.T, src string) *Template {
	t.Helper()
	tpl, err := Parse(src)
	if err != nil {
		t.Fatalf("parse %q: %v", src, err)
	}
	return tpl
}

func evalText(t *testing.T, src string, sink Sink) (Result, error) {
	t.Helper()
	env, _, _ := newEnv(t)
	return mustParse(t, src).Eval(env, sink)
}

func codeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	if err != nil {
		return "other:" + err.Error()
	}
	return ""
}

func repeat(s string, n int) string { return strings.Repeat(s, n) }

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}
