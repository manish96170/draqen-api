package publish_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

// fakeSLA records the toggles and fails on demand; paused is what module 05 holds.
type fakeSLA struct {
	paused map[uuid.UUID]bool
	calls  []publish.PauseChange
	fail   error
	order  *[]string
}

func (s *fakeSLA) Paused(context.Context, db.Querier, uuid.UUID, []uuid.UUID) (map[uuid.UUID]bool, error) {
	return s.paused, nil
}

func (s *fakeSLA) ApplyPause(_ context.Context, _ db.Tx, c publish.PauseChange, source string) error {
	if source != publish.SLASource {
		return fmt.Errorf("source %q", source)
	}
	s.calls = append(s.calls, c)
	if s.order != nil {
		*s.order = append(*s.order, "sla")
	}
	return s.fail
}

type fakeRecompute struct {
	calls [][]uuid.UUID
	fail  error
}

func (r *fakeRecompute) EnqueueRecompute(_ context.Context, _ db.Tx, _ uuid.UUID, ids []uuid.UUID) error {
	r.calls = append(r.calls, ids)
	return r.fail
}

type fakeModes map[uuid.UUID]string

func (m fakeModes) TransitionMode(_ context.Context, _ db.Querier, _ uuid.UUID, t uuid.UUID) (string, error) {
	return m[t], nil
}

type okGates struct{}

func (okGates) ValidateConfig(string, json.RawMessage, func(string) bool) string { return "" }

type entFake struct{ has bool }

func (e entFake) Has(context.Context, uuid.UUID, string) bool { return e.has }
func (e entFake) Check(context.Context, uuid.UUID, string) error {
	if e.has {
		return nil
	}
	return apperr.EntitlementRequired("draft_publish")
}
func (entFake) Limit(context.Context, uuid.UUID, string) (int64, bool)            { return 0, false }
func (entFake) CheckLimit(context.Context, uuid.UUID, string, int64, int64) error { return nil }
func (entFake) Enum(context.Context, uuid.UUID, string) (string, bool)            { return "", false }
func (entFake) Invalidate(uuid.UUID)                                              {}

type fakeAuthz struct {
	authz.Authorizer
	held  map[string]bool
	asked []string
}

func (f *fakeAuthz) Require(_ context.Context, _ reqctx.Actor, atom string, _ authz.Scope, _ bool) error {
	f.asked = append(f.asked, atom)
	if f.held[atom] {
		return nil
	}
	return apperr.New(apperr.CodeForbidden, "")
}

func holds(atoms ...string) *fakeAuthz {
	f := &fakeAuthz{held: map[string]bool{}}
	for _, a := range atoms {
		f.held[a] = true
	}
	return f
}

type recEmitter struct {
	got  []events.Event
	meta []string
}

func (r *recEmitter) Emit(ctx context.Context, ev events.Event) error {
	r.got = append(r.got, ev)
	r.meta = append(r.meta, reqctx.MetaFrom(ctx).Origin.Type)
	return nil
}
func (*recEmitter) AuditOnly(context.Context, events.AuditRow) error { return nil }
func (*recEmitter) Seal(context.Context) (int64, error)              { return 1, nil }
func (*recEmitter) SyncID() (int64, bool)                            { return 0, false }
func (*recEmitter) ChangeGroupID() uuid.UUID                         { return uuid.Nil }
func (*recEmitter) Flush(context.Context) error                      { return nil }

var _ events.Emitter = (*recEmitter)(nil)

func newDomain(t *testing.T, s *fakeStore, sla *fakeSLA, rc *fakeRecompute, has bool) *publish.Domain {
	t.Helper()
	d, err := publish.NewDomain(publish.DomainDeps{Store: s, SLA: sla, Recompute: rc, Modes: fakeModes{}, Gates: okGates{}, Entitlements: entFake{has}})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func enc(t *testing.T, d draft.Doc) json.RawMessage {
	t.Helper()
	raw, err := draft.Encode(d)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

var _ config.Domain = (*publish.Domain)(nil)
