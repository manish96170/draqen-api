package reqctx

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// systemClock stands in for clock.System until F00-U01 merges; replace then.
type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now().UTC() }

func MetaFrom(ctx context.Context) *Meta {
	if m, ok := ctx.Value(metaKey{}).(*Meta); ok && m != nil {
		return m
	}
	return &Meta{Origin: Origin{Type: "system"}, Clock: systemClock{}, Cost: new(Cost)}
}

var originActor = map[string]ActorType{"rule": "rule", "loop": "loop", "import": "import", "sync": "sync"}

// ForJob builds the worker actor (always internal) and the child meta: chain and suppress inherited, depth+1, fresh cost.
// A nil parent starts a new chain at depth 0.
func ForJob(ws uuid.UUID, runAs uuid.UUID, origin Origin, parent *Meta) (Actor, *Meta) {
	at, ok := originActor[origin.Type]
	if !ok {
		at = "system"
	}
	a := Actor{WorkspaceID: ws, UserID: runAs, OnBehalfOf: runAs, MemberType: "internal", ActorType: at, ActorID: origin.RefID}
	m := &Meta{Origin: origin, Clock: systemClock{}, Cost: new(Cost)}
	if parent == nil {
		m.ChainID = uuid.New()
	} else {
		m.RequestID, m.ChainID, m.ChainDepth = parent.RequestID, parent.ChainID, parent.ChainDepth+1
		m.ChainRules = append([]uuid.UUID(nil), parent.ChainRules...)
		m.Suppress = append([]string(nil), parent.Suppress...)
		m.IP, m.UserAgent = parent.IP, parent.UserAgent
		if parent.Clock != nil {
			m.Clock = parent.Clock
		}
	}
	if origin.Type == "rule" && origin.RefID != uuid.Nil {
		m.ChainRules = append(m.ChainRules, origin.RefID)
	}
	return a, m
}
