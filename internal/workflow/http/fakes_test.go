package workflowhttp_test

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

func id(tag string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte(tag)) }

var (
	team, typA, wf1, wf2, status = id("team"), id("typA"), id("wf1"), id("wf2"), id("status")
	s1, s2                       = id("s1"), id("s2")
)

// mem is one team in memory behind every teamtypes port.
type mem struct {
	mu      sync.Mutex
	version int
	rows    map[uuid.UUID]teamtypes.Row
	used    []rebind.Used
	hidden  []teamtypes.HiddenFor
	events  []string
	jobs    int
}

func newMem() *mem {
	return &mem{version: 1, rows: map[uuid.UUID]teamtypes.Row{typA: {IssueTypeID: typA, WorkflowID: wf1, Enabled: true}}}
}

func (m *mem) Team(context.Context, db.Querier, uuid.UUID, uuid.UUID, bool) (teamtypes.Team, error) {
	return teamtypes.Team{Version: m.version}, nil
}

func (m *mem) Rows(context.Context, db.Querier, uuid.UUID, uuid.UUID) ([]teamtypes.Row, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []teamtypes.Row
	for _, r := range m.rows {
		out = append(out, r)
	}
	return out, nil
}

func (m *mem) MissingWorkflows(context.Context, db.Querier, uuid.UUID, []uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}

func (m *mem) MissingTypes(context.Context, db.Querier, uuid.UUID, []uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}

func (m *mem) Insert(_ context.Context, _ db.Querier, _, _ uuid.UUID, r teamtypes.Row) error {
	m.rows[r.IssueTypeID] = r
	return nil
}

func (m *mem) Update(_ context.Context, _ db.Querier, _, _ uuid.UUID, r teamtypes.Row) error {
	m.rows[r.IssueTypeID] = r
	return nil
}

func (m *mem) Touch(context.Context, db.Querier, uuid.UUID, uuid.UUID, *uuid.UUID) error {
	m.version++
	return nil
}

func (m *mem) RebindActive(context.Context, db.Querier, uuid.UUID, uuid.UUID, uuid.UUID) (bool, error) {
	return false, nil
}

func (m *mem) Used(context.Context, db.Querier, uuid.UUID, uuid.UUID, uuid.UUID, uuid.UUID) ([]rebind.Used, error) {
	return m.used, nil
}

func (m *mem) Enqueue(context.Context, db.Tx, rebind.Payload) (uuid.UUID, error) {
	m.jobs++
	return id("job"), nil
}

func (m *mem) Statuses(_ context.Context, _ db.Querier, _, wf uuid.UUID) ([]*engine.Status, error) {
	if wf == wf2 {
		return []*engine.Status{{ID: s2}}, nil
	}
	return []*engine.Status{{ID: s1}}, nil
}

func (m *mem) TransitionMode(context.Context, db.Querier, uuid.UUID, uuid.UUID) (string, error) {
	return engine.ModeFree, nil
}

func (m *mem) Emit(_ context.Context, _ db.Tx, ev events.Event) error {
	m.events = append(m.events, ev.Type)
	return nil
}

func (m *mem) Bump(context.Context, db.Tx, uuid.UUID) (int64, error) { return 1, nil }

func (m *mem) StatusLive(context.Context, db.Querier, uuid.UUID, uuid.UUID) (bool, error) {
	return true, nil
}

func (m *mem) TeamLive(context.Context, db.Querier, uuid.UUID, uuid.UUID) (bool, error) {
	return true, nil
}

func (m *mem) Hidden(context.Context, db.Querier, uuid.UUID, uuid.UUID, uuid.UUID) ([]teamtypes.HiddenFor, error) {
	return m.hidden, nil
}

func (m *mem) Replace(_ context.Context, _ db.Querier, _, _, _ uuid.UUID, rows []teamtypes.HiddenFor) error {
	m.hidden = rows
	return nil
}
