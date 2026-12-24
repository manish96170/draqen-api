package fields_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fields"
)

func TestTypeConfigBounds(t *testing.T) {
	long := `{"text":{"regex":"` + strings.Repeat("a", 201) + `"}}`
	bad := map[string][]string{
		"text":   {`{"text":{"max_length":10001}}`, `{"text":{"regex":"("}}`, long, `{"bogus":1}`, `{"v":2}`, `{"number":{}}`, `[1]`},
		"number": {`{"number":{"min":5,"max":1}}`, `{"number":{"precision":7}}`, `{"number":{"max":1e30}}`, `{"number":{"unit":""}}`},
		"date":   {`{"date":{"min":"2026-02-01","max":"2026-01-01"}}`, `{"date":{"min":"x"}}`},
		"user":   {`{"user":{"allowed_role_ids":["00000000-0000-0000-0000-000000000000"]}}`},
		"select": {`{"text":{}}`},
		"url":    {`{}`},
	}
	for typ, docs := range bad {
		for _, d := range docs {
			if _, _, err := fields.ParseTypeConfig(typ, json.RawMessage(d)); err == nil {
				t.Errorf("%s %s accepted", typ, d)
			}
		}
	}
	if _, _, err := fields.ParseTypeConfig("text", json.RawMessage(strings.Repeat(" ", fields.MaxTypeConfigBytes+1))); err == nil {
		t.Error("oversized accepted")
	}
	for _, typ := range []string{"text", "number", "date", "checkbox", "select", "user"} {
		if _, canon, err := fields.ParseTypeConfig(typ, nil); err != nil || len(canon) == 0 {
			t.Errorf("%s default: %v", typ, err)
		}
	}
}

type facts struct{ archived, exists, user bool }

func (f facts) OptionState(context.Context, uuid.UUID, uuid.UUID) (bool, bool, error) {
	return f.exists, f.archived, nil
}
func (f facts) UserAllowed(context.Context, uuid.UUID, fields.UserConfig) (bool, error) {
	return f.user, nil
}

func check(t *testing.T, typ, cfg, val string, f facts) error {
	t.Helper()
	c, _, err := fields.ParseTypeConfig(typ, json.RawMessage(cfg))
	if err != nil {
		t.Fatal(err)
	}
	return fields.CheckValue(context.Background(), f, "k", fields.Value{Type: typ, Config: c, Raw: json.RawMessage(val)})
}

func TestCheckValue(t *testing.T) {
	ok := facts{exists: true, user: true}
	id := `"018f3a52-6c1d-7b2e-9a40-3d5f7e1c2b91"`
	cases := []struct {
		typ, cfg, val string
		f             facts
		pass          bool
	}{
		{"text", `{"text":{"max_length":3}}`, `"abc"`, ok, true},
		{"text", `{"text":{"max_length":3}}`, `"abcd"`, ok, false},
		{"text", ``, `"a\nb"`, ok, false},
		{"text", `{"text":{"regex":"^a+$"}}`, `"b"`, ok, false},
		{"text", ``, `5`, ok, false},
		{"text", ``, `null`, ok, true},
		{"number", `{"number":{"min":0,"max":10,"precision":1}}`, `5.5`, ok, true},
		{"number", `{"number":{"min":0,"max":10,"precision":1}}`, `5.55`, ok, false},
		{"number", `{"number":{"min":0,"max":10}}`, `11`, ok, false},
		{"number", ``, `"1"`, ok, false},
		{"date", `{"date":{"min":"2026-01-01"}}`, `"2026-02-30"`, ok, false},
		{"date", `{"date":{"min":"2026-01-01"}}`, `"2025-12-31"`, ok, false},
		{"date", `{"date":{"min":"2026-01-01"}}`, `"2026-01-02"`, ok, true},
		{"date", `{"date":{"with_time":true}}`, `"2026-01-02T10:00:00Z"`, ok, true},
		{"date", ``, `"2026-01-02T10:00:00Z"`, ok, false},
		{"checkbox", ``, `true`, ok, true},
		{"checkbox", ``, `"true"`, ok, false},
		{"select", ``, id, ok, true},
		{"select", ``, id, facts{exists: false}, false},
		{"select", ``, id, facts{exists: true, archived: true}, false},
		{"select", ``, `"nope"`, ok, false},
		{"user", ``, id, ok, true},
		{"user", ``, id, facts{}, false},
	}
	for i, c := range cases {
		if err := check(t, c.typ, c.cfg, c.val, c.f); (err == nil) != c.pass {
			t.Errorf("case %d %s %s: err %v", i, c.typ, c.val, err)
		}
	}
}

func TestArchivedOptionKeepsOldValue(t *testing.T) {
	c, _, _ := fields.ParseTypeConfig("select", nil)
	id := json.RawMessage(`"018f3a52-6c1d-7b2e-9a40-3d5f7e1c2b91"`)
	err := fields.CheckValue(context.Background(), facts{exists: true, archived: true}, "k", fields.Value{Type: "select", Config: c, Raw: id, Previous: id})
	if err != nil {
		t.Fatal(err)
	}
}
