package testkit

import (
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

type memberKey struct{ ws, user uuid.UUID }

// Members is the fake identity state behind app.set_context: per-member denied atoms plus the epoch pair. Revoke bumps the subject epoch of
// that member, BumpRoles the shared roles epoch of the workspace, exactly like the triggers of 01 3.1.2.
type Members struct {
	mu      sync.Mutex
	roles   map[uuid.UUID]int64
	subject map[memberKey]int64
	denied  map[memberKey]map[string]bool
}

func (m *Members) Epochs(ws, user uuid.UUID) reqctx.Epochs {
	m.mu.Lock()
	defer m.mu.Unlock()
	return reqctx.Epochs{Roles: m.roles[ws] + 1, Subject: m.subject[memberKey{ws, user}] + 1}
}

func (m *Members) Revoke(ws, user uuid.UUID, atom string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.subject == nil {
		m.subject, m.denied = map[memberKey]int64{}, map[memberKey]map[string]bool{}
	}
	k := memberKey{ws, user}
	if m.denied[k] == nil {
		m.denied[k] = map[string]bool{}
	}
	m.denied[k][atom] = true
	m.subject[k]++
}

func (m *Members) BumpRoles(ws uuid.UUID) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.roles == nil {
		m.roles = map[uuid.UUID]int64{}
	}
	m.roles[ws]++
}

func (m *Members) Denied(ws, user uuid.UUID, atom string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.denied[memberKey{ws, user}][atom]
}
