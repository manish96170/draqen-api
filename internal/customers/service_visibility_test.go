package customers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type cfStub struct{ visible map[string]bool }

func (c cfStub) CustomerVisible(_ context.Context, _ db.Querier, _ uuid.UUID, k string) (bool, error) {
	return c.visible[k], nil
}

func vsvc(cf CustomFieldLookup) *Service { return &Service{opt: Options{CustomFields: cf}} }

func vf(filter string) json.RawMessage {
	return json.RawMessage(`{"schema_version":1,"filter":` + filter + `}`)
}

func TestValidateVisibilityFilter(t *testing.T) {
	id := uuid.NewString()
	leaves := make([]string, 21)
	for i := range leaves {
		leaves[i] = `{"priority":{"eq":1}}`
	}
	deep := `{"and":[{"and":[{"and":[{"and":[{"priority":{"eq":1}}]}]}]}]}`
	cases := map[string]struct {
		doc json.RawMessage
		ok  bool
	}{
		"label eq":          {vf(`{"labels":{"in":["` + id + `"]}}`), true},
		"category":          {vf(`{"status.category":{"eq":"started"}}`), true},
		"created_at gte":    {vf(`{"created_at":{"gte":"2026-01-01"}}`), true},
		"custom visible":    {vf(`{"custom_fields.tier":{"eq":"gold"}}`), true},
		"custom hidden":     {vf(`{"custom_fields.secret":{"eq":"x"}}`), false},
		"reporter":          {vf(`{"reporter":{"eq":"` + id + `"}}`), false},
		"customer":          {vf(`{"customer":{"eq":"` + id + `"}}`), false},
		"text search":       {vf(`{"q":"x"}`), false},
		"unknown op":        {vf(`{"priority":{"like":1}}`), false},
		"sql in value":      {vf(`{"labels":{"eq":"1' OR '1'='1"}}`), false},
		"bad category":      {vf(`{"status.category":{"eq":"nope"}}`), false},
		"priority range":    {vf(`{"priority":{"eq":9}}`), false},
		"schema 2":          {json.RawMessage(`{"schema_version":2,"filter":{}}`), false},
		"extra key":         {json.RawMessage(`{"schema_version":1,"filter":{},"x":1}`), false},
		"not an object":     {json.RawMessage(`[]`), false},
		"21 leaves":         {vf(`{"and":[` + strings.Join(leaves, ",") + `]}`), false},
		"20 leaves":         {vf(`{"and":[` + strings.Join(leaves[:20], ",") + `]}`), true},
		"depth 4":           {vf(`{"and":[{"and":[{"and":[{"priority":{"eq":1}}]}]}]}`), true},
		"depth 5":           {vf(deep), false},
		"oversize":          {json.RawMessage(`{"schema_version":1,"filter":{"labels":{"in":["` + strings.Repeat("a", DefaultMaxFilterBytes) + `"]}}}`), false},
		"empty or":          {vf(`{"or":[]}`), false},
		"operators missing": {vf(`{"priority":{}}`), false},
	}
	s := vsvc(cfStub{map[string]bool{"tier": true}})
	for name, c := range cases {
		_, err := s.ValidateVisibilityFilter(context.Background(), nil, uuid.Nil, c.doc, 0)
		if (err == nil) != c.ok {
			t.Errorf("%s: ok=%v err=%v", name, c.ok, err)
		}
	}
	if _, err := vsvc(nil).ValidateVisibilityFilter(context.Background(), nil, uuid.Nil, vf(`{"custom_fields.tier":{"eq":"a"}}`), 0); err == nil {
		t.Error("a custom field without a lookup port must be refused")
	}
}

func TestValidateVisibilityFilterIsCanonical(t *testing.T) {
	a, err1 := vsvc(nil).ValidateVisibilityFilter(context.Background(), nil, uuid.Nil, json.RawMessage(`{"filter":{"priority":{"lt":3,"gt":1}},"schema_version":1}`), 0)
	b, err2 := vsvc(nil).ValidateVisibilityFilter(context.Background(), nil, uuid.Nil, vf(`{"priority":{"gt":1,"lt":3}}`), 0)
	if err1 != nil || err2 != nil || string(a) != string(b) || !sameJSON(a, b) {
		t.Fatalf("%s %s %v %v", a, b, err1, err2)
	}
}

func TestCostLevelBoundaries(t *testing.T) {
	for rows, want := range map[int64]string{0: CostOK, 100000: CostOK, 100001: CostSlow, 1000000: CostSlow, 1000001: CostRefused} {
		if got := CostLevel(rows); got != want {
			t.Errorf("%d: %s want %s", rows, got, want)
		}
	}
}

func TestPreviewLimiter(t *testing.T) {
	var l previewLimiter
	u, now := uuid.New(), time.Unix(0, 0)
	for i := 0; i < 3; i++ {
		if ok, _ := l.allow(u, 3, now); !ok {
			t.Fatal("refused under the limit")
		}
	}
	if ok, wait := l.allow(u, 3, now.Add(time.Second)); ok || wait <= 0 {
		t.Fatal("not limited")
	}
	if ok, _ := l.allow(uuid.New(), 3, now); !ok {
		t.Fatal("another member limited")
	}
	if ok, _ := l.allow(u, 3, now.Add(time.Minute)); !ok {
		t.Fatal("window did not slide")
	}
}

func TestSettingsPatchMergeAndChange(t *testing.T) {
	own, names := "own", "names"
	lab := uuid.New()
	old := Customer{VisibilityMode: &own, AssigneeDisplay: &names, VisibilityFilter: json.RawMessage(`{"filter": {"priority": {"eq": 1}}, "schema_version": 1}`)}
	same := mergeSettings(old, SettingsPatch{Mode: Some(&own), Filter: Some(vf(`{"priority":{"eq":1}}`))}, vf(`{"priority":{"eq":1}}`))
	if n := changedSettings(old, same, !sameJSON(old.VisibilityFilter, same.VisibilityFilter)); len(n) != 0 {
		t.Fatalf("no-op patch changed %v", n)
	}
	next := mergeSettings(old, SettingsPatch{Mode: Some[*string](nil), HideLabelID: Some(&lab), Filter: Some[json.RawMessage](nil)}, nil)
	got := changedSettings(old, next, !sameJSON(old.VisibilityFilter, next.VisibilityFilter))
	if strings.Join(got, ",") != "visibility_mode,visibility_filter,hide_label_id" || next.AssigneeDisplay != &names {
		t.Fatalf("%v", got)
	}
	if c := causesOf(got); strings.Join(c, ",") != "customer_changed,customer_filter,hide_label" {
		t.Fatalf("%v", c)
	}
}

func TestValidateSettingsPatch(t *testing.T) {
	bad, org := "x", "org"
	for name, in := range map[string]SettingsPatch{"no ref": {}, "mode": {Ref: "a", Mode: Some(&bad)}, "display": {Ref: "a", AssigneeDisplay: Some(&bad)}} {
		if validateSettingsPatch(in) == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if validateSettingsPatch(SettingsPatch{Ref: "a", Mode: Some(&org)}) != nil {
		t.Error("valid patch refused")
	}
}
