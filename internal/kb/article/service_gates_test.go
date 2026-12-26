package article

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
)

func ptrOf[T any](v T) *T { return &v }

func okInput() GateInput {
	cat, author, reviewer := uuid.New(), uuid.New(), uuid.New()
	art := Article{}
	art.Audience, art.CategoryID = kb.AudiencePublic, &cat
	return GateInput{
		Article: art,
		Draft:   Draft{Title: "T", Body: Body{Text: "body"}, AuthorID: &author, ReviewerID: &reviewer, ReviewState: ptrOf("approved"), ReviewCurrent: true},
		Chain:   []ChainNode{{ID: cat, Audience: kb.AudiencePublic}},
	}
}

func types(fs []GateFailure) (out []string) {
	for _, f := range fs {
		out = append(out, f.Type)
	}
	return out
}

func TestEvaluateGatesPassesAValidDraft(t *testing.T) {
	if fs := EvaluateGates(okInput()); len(fs) != 0 {
		t.Fatalf("gates = %v", types(fs))
	}
}

func TestEvaluateGatesNamesEachFailure(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(*GateInput)
		want []string
		miss []string
	}{
		"audience wider":     {func(in *GateInput) { in.Chain[0].Audience = kb.AudienceInternal }, []string{GateAudience}, []string{"audience"}},
		"public no category": {func(in *GateInput) { in.Article.CategoryID, in.Chain = nil, nil }, []string{GateCategory}, []string{"category_id"}},
		"no category internal": {func(in *GateInput) {
			in.Article.CategoryID, in.Chain, in.Article.Audience = nil, nil, kb.AudienceInternal
		}, nil, nil},
		"empty body":                        {func(in *GateInput) { in.Draft.Body.Text = " \n" }, []string{GateEmptyBody}, []string{"body"}},
		"empty title and body":              {func(in *GateInput) { in.Draft.Title, in.Draft.Body.Text = "  ", "" }, []string{GateEmptyBody}, []string{"title", "body"}},
		"machine":                           {func(in *GateInput) { in.Draft.MachineTranslated = true }, []string{GateMachine}, []string{"reviewed_human"}},
		"machine reviewed":                  {func(in *GateInput) { in.Draft.MachineTranslated, in.Draft.ReviewedHuman = true, true }, nil, nil},
		"review off, unreviewed":            {func(in *GateInput) { in.Draft.ReviewState = nil }, nil, nil},
		"review on, unreviewed":             {func(in *GateInput) { in.RequireReview, in.Draft.ReviewState = true, nil }, []string{GateReview}, []string{"review_state"}},
		"review on, approved by the author": {func(in *GateInput) { in.RequireReview, in.Draft.ReviewerID = true, in.Draft.AuthorID }, []string{GateReview}, []string{"review_state"}},
		"review on, edited after approval":  {func(in *GateInput) { in.RequireReview, in.Draft.ReviewCurrent = true, false }, []string{GateReview}, []string{"review_state"}},
		"review on, changes requested":      {func(in *GateInput) { in.RequireReview, in.Draft.ReviewState = true, ptrOf("changes_requested") }, []string{GateReview}, []string{"review_state"}},
		"review on, approved":               {func(in *GateInput) { in.RequireReview = true }, nil, nil},
		"slug":                              {func(in *GateInput) { in.SlugTaken = true }, []string{GateSlug}, []string{"slug"}},
		"everything": {func(in *GateInput) {
			in.Chain[0].Audience, in.Draft.Body.Text, in.Draft.MachineTranslated, in.RequireReview, in.Draft.ReviewState, in.SlugTaken = kb.AudienceInternal, "", true, true, nil, true
		}, []string{GateAudience, GateEmptyBody, GateMachine, GateReview, GateSlug}, []string{"audience", "body", "reviewed_human", "review_state", "slug"}},
	} {
		t.Run(name, func(t *testing.T) {
			in := okInput()
			c.edit(&in)
			fs := EvaluateGates(in)
			if got := types(fs); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("gates = %v, want %v", got, c.want)
			}
			var miss []string
			for _, f := range fs {
				for _, m := range f.Missing {
					miss = append(miss, m.Field)
				}
			}
			if !reflect.DeepEqual(miss, c.miss) {
				t.Fatalf("missing = %v, want %v", miss, c.miss)
			}
		})
	}
}

func TestEvaluateGatesIsDeterministic(t *testing.T) {
	in := okInput()
	in.Chain[0].Audience, in.Draft.Body.Text, in.SlugTaken = kb.AudienceInternal, "", true
	a, b := EvaluateGates(in), EvaluateGates(in)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("two evaluations differ")
	}
}

func TestGateErrorKeepsTheFrozenShapeAndAddsTheType(t *testing.T) {
	in := okInput()
	in.Chain[0].Audience, in.Draft.Body.Text = kb.AudienceInternal, ""
	e := GateError(EvaluateGates(in))
	if e.Status != 422 || string(e.Code) != "gate_failed" {
		t.Fatalf("status %d code %s", e.Status, e.Code)
	}
	raw, _ := json.Marshal(e.Extensions["gate"])
	var g struct {
		RuleID    string              `json:"rule_id"`
		Message   string              `json:"message"`
		Missing   []map[string]string `json:"missing"`
		GateType  string              `json:"gate_type"`
		GateTypes []string            `json:"gate_types"`
	}
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	if _, err := uuid.Parse(g.RuleID); err != nil || g.Message == "" || len(g.Missing) != 2 || g.GateType != GateAudience || len(g.GateTypes) != 2 {
		t.Fatalf("gate = %s", raw)
	}
	again := GateError(EvaluateGates(in))
	if again.Extensions["gate"].(map[string]any)["rule_id"] != e.Extensions["gate"].(map[string]any)["rule_id"] {
		t.Fatal("rule_id is not deterministic")
	}
}

func TestScheduleRangeNamesTheBounds(t *testing.T) {
	e := ScheduleRange(true, time.Minute, 365*24*time.Hour)
	if e.Status != 422 || e.Fields[0].Path != "publish_at" || e.Fields[0].Code != CodeScheduleRange || e.Params["min_seconds"] != 60 || e.Params["max_seconds"] != 365*24*3600 {
		t.Fatalf("%+v", e)
	}
	if e.MessageKey != KeySchedulePast || ScheduleRange(false, time.Minute, time.Hour).MessageKey != KeyScheduleRange {
		t.Fatal("message keys")
	}
}

func TestStaticSettingsDefaults(t *testing.T) {
	var s StaticSettings
	lo, hi, _ := s.ScheduleWindow(context.Background(), nil, uuid.Nil)
	d, _ := s.ReviewDueDays(context.Background(), nil, uuid.Nil)
	r, _ := s.RequireReview(context.Background(), nil, uuid.Nil)
	if lo != time.Minute || hi != 365*24*time.Hour || d != 90 || r {
		t.Fatalf("%v %v %d %v", lo, hi, d, r)
	}
}

func TestAllowAllDeniesTheListedFeatures(t *testing.T) {
	f := AllowAll{Deny: []string{"kb_public"}}
	a, _ := f.Has(context.Background(), nil, uuid.Nil, "kb")
	b, _ := f.Has(context.Background(), nil, uuid.Nil, "kb_public")
	if !a || b {
		t.Fatalf("%v %v", a, b)
	}
}

func TestInvalidStateIsA409WithTheCode(t *testing.T) {
	e := InvalidState("publish", kb.StatusArchived)
	if e.Status != 409 || e.Extensions["code"] != CodeInvalidState {
		t.Fatalf("%+v", e)
	}
	if FourEyes().Status != 403 || NothingToPublish().Fields[0].Code != CodeNothingToPublish {
		t.Fatal("four eyes or nothing_to_publish")
	}
}
