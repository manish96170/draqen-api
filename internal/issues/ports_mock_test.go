package issues

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/richtext"
)

func TestMockPortsValidate(t *testing.T) {
	if err := MockPorts().Validate(); err != nil {
		t.Fatal(err)
	}
	p := MockPorts()
	p.Gates = nil
	err := p.Validate()
	if !errors.Is(err, ErrMissingPort) || err.Error() == ErrMissingPort.Error() {
		t.Fatalf("want wrapped ErrMissingPort naming the port, got %v", err)
	}
	if (Ports{}).Validate() == nil {
		t.Fatal("zero Ports must not validate")
	}
}

func TestMocksFailClosed(t *testing.T) {
	ctx, id := context.Background(), uuid.New()
	a := &MockAuthorizer{}
	if d, _ := a.Can(ctx, reqctx.Actor{}, "issue.read", authz.Scope{}); d.Allow || d.Reason != "no_grant" {
		t.Fatal("default must deny with no_grant")
	}
	a.CanFn = func(_ context.Context, _ reqctx.Actor, atom string, _ authz.Scope) (authz.Decision, error) {
		return authz.Decision{Allow: atom == "issue.read"}, nil
	}
	if a.Require(ctx, reqctx.Actor{}, "issue.read", authz.Scope{}, false) != nil {
		t.Fatal("Require must follow the hook")
	}
	a.CanFn = func(context.Context, reqctx.Actor, string, authz.Scope) (authz.Decision, error) {
		return authz.Decision{}, ErrMockUnset
	}
	if err := a.Require(ctx, reqctx.Actor{}, "issue.read", authz.Scope{}, false); !errors.Is(err, ErrMockUnset) {
		t.Fatalf("Require must return the hook error: %v", err)
	}
	a.CanFn = nil
	if d, _ := a.Can(ctx, reqctx.Actor{}, "issue.write", authz.Scope{}); d.Allow {
		t.Fatal("unlisted atom granted")
	}
	if d, _ := a.Can(ctx, reqctx.Actor{}, "issue.read", authz.Scope{}); !d.Allow {
		t.Fatal("listed atom denied")
	}
	if a.Require(ctx, reqctx.Actor{}, "issue.write", authz.Scope{}, false) == nil {
		t.Fatal("Require must deny")
	}
	if _, err := a.Plan(ctx, reqctx.Actor{}, "issue.read"); !errors.Is(err, ErrMockUnset) {
		t.Fatalf("Plan: %v", err)
	}
	g := &MockGates{}
	if dec, err := g.CheckChange(ctx, nil, ChangeInput{}); dec != nil || !errors.Is(err, ErrMockUnset) {
		t.Fatalf("CheckChange must not allow: %v %v", dec, err)
	}
	s := &MockSecurity{}
	if ok, err := s.RowVisible(ctx, nil, reqctx.Actor{}, id); ok || !errors.Is(err, ErrMockUnset) {
		t.Fatalf("RowVisible: %v %v", ok, err)
	}
	if _, err := (&MockFields{}).Missing(ctx, nil, RequirementInput{}); !errors.Is(err, ErrMockUnset) {
		t.Fatalf("Missing: %v", err)
	}
	if err := (&MockSLA{}).Recompute(ctx, nil, SLARecomputeInput{}); err != nil {
		t.Fatalf("SLA is a no-op: %v", err)
	}
}

func TestMockHooksAndCalls(t *testing.T) {
	g := &MockGates{CheckFn: func(_ context.Context, _ db.Querier, in ChangeInput) (*ChangeDecision, error) {
		return &ChangeDecision{Allowed: in.Create}, nil
	}}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = g.CheckChange(context.Background(), nil, ChangeInput{Create: true})
		}()
	}
	wg.Wait()
	if n := g.Count("CheckChange"); n != 20 {
		t.Fatalf("count %d", n)
	}
	if g.Count("Other") != 0 {
		t.Fatal("untouched method counted")
	}
}

func TestRichTextDefaultIsNormalize(t *testing.T) {
	in := []byte(`{"schema":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hi"}]}]}}`)
	got, err := DefaultRichText.Normalize(in, richtext.Options{Profile: richtext.ProfileIssueField})
	want, werr := richtext.Normalize(in, richtext.Options{Profile: richtext.ProfileIssueField})
	if err != nil || werr != nil || got.Text != want.Text || got.Text != "hi" {
		t.Fatalf("%v %v %q %q", err, werr, got.Text, want.Text)
	}
	if _, err := DefaultRichText.Normalize([]byte(`{"schema":1,"doc":{"type":"script"}}`), richtext.Options{Profile: richtext.ProfileIssueField}); err == nil {
		t.Fatal("unknown node accepted")
	}
}
