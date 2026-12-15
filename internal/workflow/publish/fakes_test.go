package publish_test

import (
	"context"
	"fmt"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

func id(n int) uuid.UUID { return uuid.MustParse(fmt.Sprintf("00000000-0000-4000-8000-%012d", n)) }

var ws = id(1000)

func txCtx() context.Context { return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws}) }

func st(n int, cat string, def bool, key string) draft.Status {
	return draft.Status{ID: id(n), NameI18n: map[string]string{"en": fmt.Sprintf("S%d", n)}, Category: cat, Color: "#8A8F98", IsDefault: def, SortKey: key}
}

func edge(n, from, to int) draft.Transition {
	f := id(from)
	return draft.Transition{ID: id(n), FromStatusID: &f, ToStatusID: id(to), IsEnabled: true, AccessMode: "everyone", SortKey: fmt.Sprintf("e%d", n),
		ACL: []draft.Subject{}, Gates: []draft.Gate{}}
}

func baseDoc() draft.Doc {
	return draft.Doc{V: 1, Workflow: draft.Meta{NameI18n: map[string]string{"en": "W"}},
		Statuses:    []draft.Status{st(1, "backlog", true, "a"), st(2, "started", false, "b"), st(3, "completed", false, "c"), st(4, "canceled", false, "d")},
		Transitions: []draft.Transition{edge(11, 1, 2), edge(12, 2, 3)}, SLAPauseIDs: []uuid.UUID{}, Deletions: []draft.Deletion{}}
}

// fakeStore records what the plan wrote; Fail makes Write fail after it has recorded (the publish must then leave nothing: the caller rolls back).
type fakeStore struct {
	publish.PgStore
	mu      sync.Mutex
	live    draft.Doc
	info    publish.LiveInfo
	states  map[uuid.UUID]publish.StatusState
	teams   []uuid.UUID
	issues  map[uuid.UUID]int
	refs    map[uuid.UUID]int
	roles   map[uuid.UUID]bool
	groups  map[uuid.UUID]bool
	latest  publish.DraftRef
	hasDraf bool
	wrote   []publish.Plan
	order   *[]string
	failErr error
}

func newStore() *fakeStore {
	return &fakeStore{live: baseDoc(), info: publish.LiveInfo{Found: true}, states: map[uuid.UUID]publish.StatusState{}, issues: map[uuid.UUID]int{}, refs: map[uuid.UUID]int{},
		roles: map[uuid.UUID]bool{}, groups: map[uuid.UUID]bool{}, order: &[]string{}}
}

func (f *fakeStore) Live(context.Context, db.Querier, uuid.UUID, uuid.UUID) (draft.Doc, publish.LiveInfo, error) {
	return f.live, f.info, nil
}

func (f *fakeStore) Lock(context.Context, db.Tx, uuid.UUID, uuid.UUID) error {
	*f.order = append(*f.order, "lock")
	return nil
}

func (f *fakeStore) Write(_ context.Context, _ db.Tx, _ uuid.UUID, p publish.Plan) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.wrote = append(f.wrote, p)
	*f.order = append(*f.order, "write")
	return 7, f.failErr
}

func (f *fakeStore) StatusStates(_ context.Context, _ db.Querier, _ uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]publish.StatusState, error) {
	out := map[uuid.UUID]publish.StatusState{}
	for _, i := range ids {
		if s, ok := f.states[i]; ok {
			out[i] = s
		}
	}
	return out, nil
}

func (f *fakeStore) Teams(context.Context, db.Querier, uuid.UUID, uuid.UUID) ([]uuid.UUID, error) {
	return f.teams, nil
}

func (f *fakeStore) IssueCounts(_ context.Context, _ db.Querier, _ uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	return pick(f.issues, ids), nil
}

func (f *fakeStore) References(_ context.Context, _ db.Querier, _ uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	return pick(f.refs, ids), nil
}

func pick(m map[uuid.UUID]int, ids []uuid.UUID) map[uuid.UUID]int {
	out := map[uuid.UUID]int{}
	for _, i := range ids {
		out[i] = m[i]
	}
	return out
}

func (f *fakeStore) RolesExist(context.Context, db.Querier, uuid.UUID, []uuid.UUID) (map[uuid.UUID]bool, error) {
	return f.roles, nil
}

func (f *fakeStore) GroupsExist(context.Context, db.Querier, uuid.UUID, []uuid.UUID) (map[uuid.UUID]bool, error) {
	return f.groups, nil
}

func (f *fakeStore) Exists(context.Context, db.Querier, uuid.UUID, uuid.UUID) (bool, error) {
	return f.info.Found, nil
}

func (f *fakeStore) LockLatestDraft(context.Context, db.Tx, uuid.UUID, uuid.UUID) (publish.DraftRef, bool, error) {
	return f.latest, f.hasDraf, nil
}
