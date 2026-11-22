package reqctx

import (
	"context"

	"github.com/google/uuid"
)

const stub = "reqctx: not implemented (F00-U02)"

func (a Actor) System(ws uuid.UUID) Actor { panic(stub) }

func (a Actor) IsSystem() bool { panic(stub) }

func WithActor(ctx context.Context, a Actor) context.Context { panic(stub) }

func ActorFrom(ctx context.Context) (Actor, bool) { panic(stub) }

// MustActor panics only in tests; production returns a system-less zero Actor and logs.
func MustActor(ctx context.Context) Actor { panic(stub) }

func WithMeta(ctx context.Context, m *Meta) context.Context { panic(stub) }

// MetaFrom never returns nil: it returns a default meta with the System clock.
func MetaFrom(ctx context.Context) *Meta { panic(stub) }

// ForJob builds the worker actor (member_type internal) and the child meta (chain inherited, depth+1).
func ForJob(ws uuid.UUID, runAs uuid.UUID, origin Origin, parent *Meta) (Actor, *Meta) { panic(stub) }

// Add adds request cost units (handlers add the real cost).
func (c *Cost) Add(units float64) { panic(stub) }

// Items adds n objects.
func (c *Cost) Items(n int) { panic(stub) }
