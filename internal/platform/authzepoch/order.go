package authzepoch

import (
	"slices"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// state is what one transaction attempt has bumped so far (kept in TxInfo.Local, so a retry starts empty): the workspace row, and the member rows with
// the highest one locked. It makes "once per transaction" and "ascending across calls" true for callers that bump in several steps.
type state struct {
	mu     sync.Mutex
	roles  bool
	bumped map[uuid.UUID]bool
	last   uuid.UUID
}

func stateOf(ti db.TxInfo) *state {
	ti.Local.Mu.Lock()
	defer ti.Local.Mu.Unlock()
	st, ok := ti.Local.V.(*state)
	if !ok {
		st = &state{bumped: map[uuid.UUID]bool{}}
		ti.Local.V = st
	}
	return st
}

// plan drops the members already bumped and refuses a call that would lock the workspace row after a member row, or a member row below the highest one.
func (s *state) plan(roles bool, users []uuid.UUID) ([]uuid.UUID, error) {
	users = slices.DeleteFunc(users, func(u uuid.UUID) bool { return s.bumped[u] })
	if roles && !s.roles && len(s.bumped) > 0 {
		return nil, ErrOutOfOrder
	}
	if len(users) > 0 && len(s.bumped) > 0 && slices.Compare(users[0][:], s.last[:]) < 0 {
		return nil, ErrOutOfOrder
	}
	return users, nil
}

func (s *state) done(users []uuid.UUID) {
	for _, u := range users {
		s.bumped[u] = true
	}
	s.last = users[len(users)-1]
}
