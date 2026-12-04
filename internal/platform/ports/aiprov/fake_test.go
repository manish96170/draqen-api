package aiprov

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

var ctx = context.Background()

func req() CompleteReq {
	return CompleteReq{Model: "m", MaxTokens: 50, Messages: []Message{{RoleSystem, "be brief"}, {RoleUser, "hello"}}}
}

func newFake(t *testing.T) *Fake {
	t.Helper()
	f, err := NewFake(8)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestCompleteEchoJSONAndTruncation(t *testing.T) {
	f := newFake(t)
	r, err := f.Complete(ctx, req())
	if err != nil || r.Text != "hello" || r.FinishReason != FinishStop || r.InputTokens != 4 || r.OutputTokens != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	q := req()
	q.JSON = true
	r, _ = f.Complete(ctx, q)
	var v map[string]string
	if json.Unmarshal([]byte(r.Text), &v) != nil || v["echo"] != "hello" {
		t.Fatalf("not JSON: %q", r.Text)
	}
	q = req()
	q.JSON, q.MaxTokens = false, 1
	q.Messages[1].Content = "abcdefghij"
	if r, _ = f.Complete(ctx, q); r.Text != "abcd" || r.FinishReason != FinishLength {
		t.Fatalf("%+v", r)
	}
}

func TestCompleteValidationTable(t *testing.T) {
	mut := map[string]func(*CompleteReq){
		"no model":      func(r *CompleteReq) { r.Model = "" },
		"no messages":   func(r *CompleteReq) { r.Messages = nil },
		"zero tokens":   func(r *CompleteReq) { r.MaxTokens = 0 },
		"huge tokens":   func(r *CompleteReq) { r.MaxTokens = MaxCompleteTokens + 1 },
		"bad role":      func(r *CompleteReq) { r.Messages[0].Role = "tool" },
		"empty content": func(r *CompleteReq) { r.Messages[0].Content = "" },
		"ends with bot": func(r *CompleteReq) { r.Messages[1].Role = RoleAssistant },
		"too many":      func(r *CompleteReq) { r.Messages = append(make([]Message, MaxMessages), r.Messages...) },
		"model newline": func(r *CompleteReq) { r.Model = "a\nb" },
	}
	for name, m := range mut {
		r := req()
		m(&r)
		if _, err := newFake(t).Complete(ctx, r); !errors.Is(err, ports.ErrInvalid) {
			t.Errorf("%s accepted: %v", name, err)
		}
	}
	if len(Roles()) != 3 {
		t.Fatal("roles list is closed at three")
	}
}

func TestEmbedDimensionStableDeterministicAndUnit(t *testing.T) {
	f := newFake(t)
	a, err := f.Embed(ctx, "m", []string{"x", "y"})
	if err != nil || len(a) != 2 || len(a[0]) != 8 || len(a[1]) != 8 {
		t.Fatalf("%v %v", a, err)
	}
	b, _ := f.Embed(ctx, "m", []string{"y"})
	if fmt.Sprint(b[0]) != fmt.Sprint(a[1]) || fmt.Sprint(a[0]) == fmt.Sprint(a[1]) {
		t.Fatal("not deterministic or not input-specific")
	}
	var n float64
	for _, v := range a[0] {
		n += float64(v) * float64(v)
	}
	if n < 0.999 || n > 1.001 {
		t.Fatalf("norm %v", n)
	}
	if c, _ := f.Embed(ctx, "other", []string{"x"}); fmt.Sprint(c[0]) == fmt.Sprint(a[0]) {
		t.Fatal("model must change the vector")
	}
}

func TestEmbedValidation(t *testing.T) {
	f := newFake(t)
	cases := map[string]struct {
		model string
		in    []string
	}{"no inputs": {"m", nil}, "empty input": {"m", []string{""}}, "no model": {"", []string{"x"}},
		"oversize": {"m", []string{strings.Repeat("a", MaxEmbedInputBytes+1)}}, "too many": {"m", make([]string, MaxEmbedInputs+1)}}
	for name, c := range cases {
		if _, err := f.Embed(ctx, c.model, c.in); !errors.Is(err, ports.ErrInvalid) {
			t.Errorf("%s accepted: %v", name, err)
		}
	}
	if _, err := NewFake(0); !errors.Is(err, ports.ErrInvalid) {
		t.Error("dim 0 accepted")
	}
}

func TestPromptNeverInErrorsAndConcurrent(t *testing.T) {
	f := newFake(t)
	r := req()
	r.MaxTokens = 0
	r.Messages[1].Content = "my-secret-prompt"
	_, err := f.Complete(ctx, r)
	if strings.Contains(fmt.Sprint(err, f), "my-secret-prompt") {
		t.Fatal("prompt leaked")
	}
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = f.Complete(ctx, req())
			_, _ = f.Embed(ctx, "m", []string{"a"})
			_ = f.Probe(ctx)
		}()
	}
	wg.Wait()
	if err := f.Caps().Validate(KnownCaps(), nil); err != nil {
		t.Fatal(err)
	}
}
