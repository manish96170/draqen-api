package engine

import (
	"sort"

	"github.com/google/uuid"
)

// Subject is one ACL or visibility subject: Kind role|group|member_type|everyone, ID for role and group, MemberType for member_type.
type Subject struct {
	Kind       string
	ID         uuid.UUID
	MemberType string
	Effect     string // allow | deny (ACL only)
}

// Edge is one enabled workflow_transitions row with its ACL. From is nil for the wildcard edge (NULL,to). Disabled edges are not loaded: they
// contribute no ACL and no gates and do not allow a move in strict mode (RULE-9).
type Edge struct {
	ID         uuid.UUID
	From       *uuid.UUID
	To         uuid.UUID
	Restricted bool
	Subjects   []Subject
}

type edgeKey struct{ from, to uuid.UUID }

// Snapshot is the immutable read model of one workflow: live statuses by sort key and the enabled edges. It is shared between goroutines.
type Snapshot struct {
	ID       uuid.UUID
	Epoch    int64
	Statuses []*Status
	byID     map[uuid.UUID]*Status
	edges    map[edgeKey]*Edge
}

func NewSnapshot(id uuid.UUID, epoch int64, statuses []*Status, edges []*Edge) *Snapshot {
	s := &Snapshot{ID: id, Epoch: epoch, Statuses: statuses, byID: map[uuid.UUID]*Status{}, edges: map[edgeKey]*Edge{}}
	sort.SliceStable(s.Statuses, func(i, j int) bool { return s.Statuses[i].SortKey < s.Statuses[j].SortKey })
	for _, st := range statuses {
		s.byID[st.ID] = st
	}
	for _, e := range edges {
		var from uuid.UUID
		if e.From != nil {
			from = *e.From
		}
		s.edges[edgeKey{from, e.To}] = e
	}
	return s
}

func (s *Snapshot) Status(id uuid.UUID) *Status { return s.byID[id] }

func (s *Snapshot) Exact(from, to uuid.UUID) *Edge { return s.edges[edgeKey{from, to}] }

func (s *Snapshot) Wildcard(to uuid.UUID) *Edge { return s.edges[edgeKey{uuid.Nil, to}] }

func (s *Snapshot) Default() *Status {
	for _, st := range s.Statuses {
		if st.IsDefault {
			return st
		}
	}
	return nil
}

// Holdings is what a user holds in a team: the member type, roles at workspace scope or the team's scope (the base role included) and groups.
type Holdings struct {
	MemberType string
	Roles      map[uuid.UUID]bool
	Groups     map[uuid.UUID]bool
}

func (h Holdings) holds(s Subject) bool {
	switch s.Kind {
	case "everyone":
		return true
	case "member_type":
		return h.MemberType != "" && s.MemberType == h.MemberType
	case "group":
		return h.Groups[s.ID]
	case "role":
		return h.Roles[s.ID]
	}
	return false
}
