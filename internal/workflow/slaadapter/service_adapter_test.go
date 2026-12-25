package slaadapter_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
	"github.com/manish96170/draqen-api/internal/workflow/slaadapter"
)

func TestNewRejectsNil(t *testing.T) {
	var np *fakePort
	if _, err := slaadapter.New(nil, fakeEnts{}); !errors.Is(err, slaadapter.ErrBadDeps) {
		t.Fatal(err)
	}
	if _, err := slaadapter.New(np, fakeEnts{}); !errors.Is(err, slaadapter.ErrBadDeps) {
		t.Fatal(err)
	}
	if _, err := slaadapter.New(&fakePort{}, nil); !errors.Is(err, slaadapter.ErrBadDeps) {
		t.Fatal(err)
	}
}

func TestApplyPauseTransitions(t *testing.T) {
	cases := []struct {
		name    string
		stored  bool
		want    bool
		wantSet bool
	}{
		{"none to pause (also status added with pause)", false, true, true},
		{"pause to none (also paused status removed)", true, false, true},
		{"unchanged on", true, true, false},
		{"unchanged off", false, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := ctxWS()
			id := uuid.New()
			p := &fakePort{paused: map[uuid.UUID]bool{id: tc.stored}}
			if err := newAdapter(t, p, nil).ApplyPause(ctx, nil, chg(id, tc.want), publish.SLASource); err != nil {
				t.Fatal(err)
			}
			if got := len(p.calls) == 1; got != tc.wantSet {
				t.Fatalf("set called=%v want %v", got, tc.wantSet)
			}
			if tc.wantSet && (p.calls[0].Enabled != tc.want || p.calls[0].Source != slaadapter.SourceEditor) {
				t.Fatalf("call %+v", p.calls[0])
			}
		})
	}
}

// allowedSources mirrors the CHECK on sla_pause_rules.source in db/migrations/sla/20261210130100_sla_policies.sql and contract/sla.yaml.
var allowedSources = map[string]bool{"workflow_editor": true, "blueprint": true, "policy": true}

func TestEntitlement(t *testing.T) {
	id := uuid.New()
	for name, tc := range map[string]struct {
		err      error
		want402  bool
		wantErr  bool
		wantSets int
	}{
		"on":             {nil, false, false, 1},
		"off required":   {&entitlements.RequiredError{Feature: "sla"}, true, true, 0},
		"off apperr":     {apperr.EntitlementRequired("sla"), true, true, 0},
		"lookup failure": {errBoom, false, true, 0},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, _ := ctxWS()
			p := &fakePort{paused: map[uuid.UUID]bool{}}
			err := newAdapter(t, p, tc.err).ApplyPause(ctx, nil, chg(id, true), publish.SLASource)
			if (err != nil) != tc.wantErr || len(p.calls) != tc.wantSets {
				t.Fatalf("err=%v calls=%d", err, len(p.calls))
			}
			if tc.err != nil && p.reads != 0 {
				t.Fatal("port read without the entitlement")
			}
			if tc.wantErr && tc.want402 {
				wrapped := fmt.Errorf("publish: SLA write-through: %w", err)
				e := apperr.Wrap(wrapped)
				status, _ := apperr.Policy{EntitlementStatus: 402}.Render(e, "req", "en")
				if status != 402 || e.Code != apperr.CodeEntitlementRequired {
					t.Fatalf("mapped to %d %s", status, e.Code)
				}
			}
			if tc.wantErr && !tc.want402 && !errors.Is(err, errBoom) {
				t.Fatal("lookup error not wrapped")
			}
		})
	}
}

func TestSourceIsInContractEnum(t *testing.T) {
	ctx, _ := ctxWS()
	id := uuid.New()
	p := &fakePort{paused: map[uuid.UUID]bool{}}
	if err := newAdapter(t, p, nil).ApplyPause(ctx, nil, chg(id, true), publish.SLASource); err != nil {
		t.Fatal(err)
	}
	if len(p.calls) != 1 || !allowedSources[p.calls[0].Source] {
		t.Fatalf("source %+v", p.calls)
	}
}

func TestNoChangeNoLookup(t *testing.T) {
	ctx, ws := ctxWS()
	p := &fakePort{paused: map[uuid.UUID]bool{}}
	a := newAdapter(t, p, errBoom)
	if m, err := a.Paused(ctx, nil, ws, nil); err != nil || len(m) != 0 || p.reads != 0 {
		t.Fatalf("empty read: %v", err)
	}
}

func TestPortErrorsPropagate(t *testing.T) {
	ctx, _ := ctxWS()
	id := uuid.New()
	p := &fakePort{paused: map[uuid.UUID]bool{}, failSet: errBoom}
	if err := newAdapter(t, p, nil).ApplyPause(ctx, nil, chg(id, true), publish.SLASource); !errors.Is(err, errBoom) {
		t.Fatal(err)
	}
	if p.paused[id] || len(p.calls) != 0 {
		t.Fatal("partial state")
	}
	p = &fakePort{paused: map[uuid.UUID]bool{}, failGet: errBoom}
	if err := newAdapter(t, p, nil).ApplyPause(ctx, nil, chg(id, true), publish.SLASource); !errors.Is(err, errBoom) {
		t.Fatal(err)
	}
	if _, err := newAdapter(t, p, nil).Paused(ctx, nil, uuid.New(), []uuid.UUID{id}); !errors.Is(err, errBoom) {
		t.Fatal(err)
	}
}

func TestRejectsBadInput(t *testing.T) {
	p := &fakePort{paused: map[uuid.UUID]bool{}}
	a := newAdapter(t, p, nil)
	ctx, _ := ctxWS()
	bad := []publish.PauseChange{chg(uuid.Nil, true), {StatusID: uuid.New(), AppliesTo: "x", ReasonKey: "r"}, {StatusID: uuid.New(), AppliesTo: publish.AppliesToResolution}}
	for _, c := range bad {
		if err := a.ApplyPause(ctx, nil, c, publish.SLASource); !errors.Is(err, slaadapter.ErrBadChange) {
			t.Fatalf("%+v: %v", c, err)
		}
	}
	if err := a.ApplyPause(ctx, nil, chg(uuid.New(), true), ""); !errors.Is(err, slaadapter.ErrBadChange) {
		t.Fatal(err)
	}
	if err := a.ApplyPause(context.Background(), nil, chg(uuid.New(), true), publish.SLASource); !errors.Is(err, slaadapter.ErrNoWorkspace) {
		t.Fatal(err)
	}
	if len(p.calls) != 0 || p.reads != 0 {
		t.Fatal("port touched")
	}
}
