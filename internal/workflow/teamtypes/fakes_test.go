package teamtypes_test

import (
	"context"
	"sort"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

func id(tag string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte(tag)) }

var (
	ws, team   = id("ws"), id("team")
	typA, typB = id("typA"), id("typB")
	wf1, wf2   = id("wf1"), id("wf2")
	s1a, s1b   = id("s1a"), id("s1b")
	s2a, s2b   = id("s2a"), id("s2b")
	actor      = reqctx.Actor{WorkspaceID: ws, UserID: id("user"), MemberType: "internal"}
	bg         = db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws})
	ptr        = func(u uuid.UUID) *uuid.UUID { return &u }
)

type fakeAuthz struct {
	authz.Authorizer
	deny  map[string]bool
	asked []string
}

func (f *fakeAuthz) Require(_ context.Context, _ reqctx.Actor, atom string, _ authz.Scope, _ bool) error {
	f.asked = append(f.asked, atom)
	if f.deny[atom] {
		return apperr.New(apperr.CodeForbidden, "")
	}
	return nil
}

// store is one team in memory; it implements Store, Rebinds, rebind.StatusReader, ModeSource, Emitter and Bumper.
type store struct {
	version  int
	rows     map[uuid.UUID]teamtypes.Row
	known    map[uuid.UUID]bool
	used     map[uuid.UUID][]rebind.Used
	statuses map[uuid.UUID][]*engine.Status
	running  map[uuid.UUID]bool
	jobs     []rebind.Payload
	emitted  []string
	bumps    int
	order    []string
	noTeam   bool
}

func newStore() *store {
	return &store{version: 3, known: map[uuid.UUID]bool{typA: true, typB: true, wf1: true, wf2: true},
		rows:     map[uuid.UUID]teamtypes.Row{typA: {IssueTypeID: typA, WorkflowID: wf1, Enabled: true, Position: 1}},
		used:     map[uuid.UUID][]rebind.Used{},
		statuses: map[uuid.UUID][]*engine.Status{wf2: {{ID: s2a}, {ID: s2b}}, wf1: {{ID: s1a}, {ID: s1b}}},
		running:  map[uuid.UUID]bool{}}
}

func (s *store) Team(_ context.Context, _ db.Querier, _, _ uuid.UUID, lock bool) (teamtypes.Team, error) {
	if s.noTeam {
		return teamtypes.Team{}, teamtypes.ErrTeamNotFound
	}
	if lock {
		s.order = append(s.order, "team-lock")
	}
	return teamtypes.Team{DefaultWorkflowID: ptr(wf1), Version: s.version}, nil
}

func (s *store) Rows(context.Context, db.Querier, uuid.UUID, uuid.UUID) ([]teamtypes.Row, error) {
	var out []teamtypes.Row
	for _, r := range s.rows {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IssueTypeID.String() < out[j].IssueTypeID.String() })
	return out, nil
}

func (s *store) missing(ids []uuid.UUID) []uuid.UUID {
	var out []uuid.UUID
	for _, i := range ids {
		if !s.known[i] {
			out = append(out, i)
		}
	}
	return out
}

func (s *store) MissingWorkflows(_ context.Context, _ db.Querier, _ uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return s.missing(ids), nil
}

func (s *store) MissingTypes(_ context.Context, _ db.Querier, _ uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return s.missing(ids), nil
}

func (s *store) Insert(_ context.Context, _ db.Querier, _, _ uuid.UUID, r teamtypes.Row) error {
	s.rows[r.IssueTypeID] = r
	return nil
}

func (s *store) Update(_ context.Context, _ db.Querier, _, _ uuid.UUID, r teamtypes.Row) error {
	s.rows[r.IssueTypeID] = r
	return nil
}

func (s *store) Touch(context.Context, db.Querier, uuid.UUID, uuid.UUID, *uuid.UUID) error {
	s.version++
	return nil
}

func (s *store) RebindActive(_ context.Context, _ db.Querier, _, _, typ uuid.UUID) (bool, error) {
	return s.running[typ], nil
}

func (s *store) Used(_ context.Context, _ db.Querier, _, _, typ, _ uuid.UUID) ([]rebind.Used, error) {
	return s.used[typ], nil
}

func (s *store) Enqueue(_ context.Context, _ db.Tx, p rebind.Payload) (uuid.UUID, error) {
	s.jobs = append(s.jobs, p)
	return id("job"), nil
}

func (s *store) Statuses(_ context.Context, _ db.Querier, _, wf uuid.UUID) ([]*engine.Status, error) {
	return s.statuses[wf], nil
}

func (s *store) TransitionMode(context.Context, db.Querier, uuid.UUID, uuid.UUID) (string, error) {
	return engine.ModeStrict, nil
}

func (s *store) Emit(_ context.Context, _ db.Tx, ev events.Event) error {
	s.emitted = append(s.emitted, ev.Type)
	return nil
}

func (s *store) Bump(context.Context, db.Tx, uuid.UUID) (int64, error) {
	s.bumps++
	s.order = append(s.order, "bump")
	return int64(s.bumps), nil
}

func service(s *store, a authz.Authorizer) *teamtypes.Service {
	svc, err := teamtypes.New(teamtypes.Deps{Authz: a, Store: s, Rebinds: s, Targets: s, Mode: s, Emit: s, Bump: s})
	if err != nil {
		panic(err)
	}
	return svc
}
