package lifecycle_test

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/lifecycle"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

var wsID, wfID = uuid.MustParse("018f3a52-6c1d-7b2e-9a40-3d5f7e1c2b01"), uuid.MustParse("018f3a52-6c1d-7b2e-9a40-3d5f7e1c2b02")

type mem struct {
	row       lifecycle.Row
	found     bool
	bindings  int
	draft     publish.DraftRef
	hasDraft  bool
	gates     []lifecycle.GateType
	events    []string
	discarded []uuid.UUID
	validated []uuid.UUID
	plan      map[string]bool
}

func newMem() *mem {
	return &mem{found: true, row: lifecycle.Row{ID: wfID, NameDefault: "One", Version: 3}, plan: map[string]bool{}}
}

func (m *mem) Row(context.Context, db.Querier, uuid.UUID, uuid.UUID, bool) (lifecycle.Row, bool, error) {
	return m.row, m.found, nil
}

func (m *mem) Usage(context.Context, db.Querier, uuid.UUID, uuid.UUID) (lifecycle.Usage, error) {
	return lifecycle.Usage{Teams: m.bindings}, nil
}

func (m *mem) Bindings(context.Context, db.Querier, uuid.UUID, uuid.UUID) (int, error) {
	return m.bindings, nil
}

func (m *mem) SetArchived(_ context.Context, _ db.Querier, _, _ uuid.UUID, at *time.Time) (int, error) {
	m.row.ArchivedAt = at
	m.row.Version++
	return m.row.Version, nil
}

func (m *mem) Draft(context.Context, db.Querier, uuid.UUID, uuid.UUID) (lifecycle.Draft, bool, error) {
	return lifecycle.Draft{}, false, nil
}

func (m *mem) GateTypes(context.Context, db.Querier) ([]lifecycle.GateType, error) {
	return m.gates, nil
}

func (m *mem) Live(context.Context, db.Querier, uuid.UUID, uuid.UUID) (draft.Doc, publish.LiveInfo, error) {
	return draft.Doc{V: draft.Version}, publish.LiveInfo{Found: m.found}, nil
}

func (m *mem) Exists(context.Context, db.Querier, uuid.UUID, uuid.UUID) (bool, error) {
	return m.found, nil
}

func (m *mem) LatestDraft(context.Context, db.Querier, uuid.UUID, uuid.UUID) (publish.DraftRef, bool, error) {
	return m.draft, m.hasDraft, nil
}

func (m *mem) LockLatestDraft(context.Context, db.Tx, uuid.UUID, uuid.UUID) (publish.DraftRef, bool, error) {
	return m.draft, m.hasDraft, nil
}

func (m *mem) Discard(_ context.Context, _ db.Tx, id, _ uuid.UUID) error {
	m.discarded = append(m.discarded, id)
	return nil
}

func (m *mem) Validate(_ context.Context, _ db.Tx, id uuid.UUID) (config.Validation, error) {
	m.validated = append(m.validated, id)
	return config.Validation{OK: true}, nil
}

func (m *mem) Emit(_ context.Context, _ db.Tx, ev events.Event) error {
	m.events = append(m.events, ev.Type)
	return nil
}

func (m *mem) Has(_ context.Context, _ uuid.UUID, key string) bool { return m.plan[key] }

func (m *mem) Known(key string) bool { return key != "role_in" }

func service(t testkitT, m *mem, a *testkit.Authorizer) *lifecycle.Service {
	t.Helper()
	s, err := lifecycle.New(lifecycle.Deps{Authz: a, Store: m, Live: m, Drafts: m, Config: m, Registry: m, Emit: m, Entitlements: m})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type testkitT interface {
	Helper()
	Fatal(...any)
}
