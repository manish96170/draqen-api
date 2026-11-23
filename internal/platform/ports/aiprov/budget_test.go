package aiprov

import (
	"context"
	"encoding/json"
	"testing"
	"unicode/utf8"
)

func TestOutputFitsTokenBudget(t *testing.T) {
	f, _ := NewFake(4)
	for _, max := range []int{1, 2, 3, 4, 5, 10} {
		for _, js := range []bool{false, true} {
			r, err := f.Complete(context.Background(), CompleteReq{Model: "m", MaxTokens: max, JSON: js, Messages: []Message{{Role: RoleUser, Content: "€€€€€€€€abc"}}})
			if err != nil {
				t.Fatal(err)
			}
			if r.OutputTokens > max || !utf8.ValidString(r.Text) {
				t.Errorf("max=%d json=%v: tokens=%d valid=%v", max, js, r.OutputTokens, utf8.ValidString(r.Text))
			}
			if js && r.Text != "" && !json.Valid([]byte(r.Text)) {
				t.Errorf("max=%d: invalid JSON %q", max, r.Text)
			}
		}
	}
	r, _ := f.Complete(context.Background(), CompleteReq{Model: "m", MaxTokens: 1, JSON: true, Messages: []Message{{Role: RoleUser, Content: "abc"}}})
	if r.Text != "" || r.FinishReason != FinishLength || r.OutputTokens != 0 {
		t.Fatalf("budget below empty JSON object: %+v", r)
	}
}
