package gates

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// nonInteractiveVia lists the origins that cannot answer a prompt (Q10): a gate failure there fails the whole change.
var nonInteractiveVia = []string{"rule", "git", "macro", "import", "loop", "sync"}

// Service is the Evaluator. It is pure given the loader, the matcher, the policy and the type ports: it reads and never writes (F06 8.3).
type Service struct {
	reg     *Registry
	loader  Loader
	matcher Matcher
	policy  Policy
	reqs    FieldRequirements
}

// WithRequirements adds the F06b field-config requirement check whose failures are unioned into the outcome (RULE-21). Without it only gates run.
func (e *Service) WithRequirements(r FieldRequirements) *Service { e.reqs = r; return e }

var _ Evaluator = (*Service)(nil)

func NewEvaluator(reg *Registry, l Loader, m Matcher, p Policy) (*Service, error) {
	if reg == nil || l == nil || m == nil || p == nil {
		return nil, ErrBadDeps
	}
	return &Service{reg: reg, loader: l, matcher: m, policy: p}, nil
}

func (e *Service) interactive(ch *Change) bool { return !slices.Contains(nonInteractiveVia, ch.Via) }

// Evaluate runs every selected gate, none short-circuits (RULE-15). Order of settling: system actor (bypass, RULE-18; recorded by Outcome.Stage), importer bypass
// (RULE-24), evaluation, override (RULE-23), then the non-interactive verdict (Q10). A loader, matcher or type error is returned as error and the
// caller rolls back: nothing passes on an error.
func (e *Service) Evaluate(ctx context.Context, q db.Querier, ch *Change) (*Outcome, error) {
	exact, wild, err := e.loader.Load(ctx, q, ch.Workspace, ch.WorkflowID, ch.From, ch.To)
	if err != nil {
		return nil, err
	}
	sel, err := Select(ctx, e.reg, e.matcher, ch, exact, wild)
	if err != nil {
		return nil, err
	}
	out := &Outcome{types: map[uuid.UUID]string{}}
	for _, g := range sel {
		out.types[g.ID] = g.Type
	}
	if ch.Actor.ActorType == reqctx.ActorType("system") {
		out.Bypassed = gateIDs(sel)
		return out, nil
	}
	if ch.BypassGates {
		grant, ok, err := e.bypass(ctx, q, ch)
		if err != nil {
			return nil, err
		}
		if ok {
			out.Bypassed, out.BypassGrant = gateIDs(sel), grant
			return out, nil
		}
		out.BypassDenied = true
	}
	if out.Failures, err = e.run(ctx, q, ch, sel); err != nil {
		return nil, err
	}
	if err = e.unionRequirements(ctx, q, ch, out); err != nil {
		return nil, err
	}
	if err := e.applyOverride(ctx, q, ch, out); err != nil {
		return nil, err
	}
	out.NonInteractive = len(out.Failures) > 0 && !e.interactive(ch)
	return out, nil
}

// bypass is true only for the importer path with the atom and an active grant (RULE-24); any other origin never bypasses.
func (e *Service) bypass(ctx context.Context, q db.Querier, ch *Change) (uuid.UUID, bool, error) {
	if ch.Via != "import" {
		return uuid.Nil, false, nil
	}
	return e.policy.CanBypass(ctx, q, ch.Actor, ch.TeamID)
}

func (e *Service) run(ctx context.Context, q db.Querier, ch *Change, sel []Gate) ([]GateFailure, error) {
	var fails []GateFailure
	for _, g := range sel {
		t, ok := e.reg.Get(g.Type)
		if !ok {
			fails = append(fails, failure(ch, g, Result{Missing: []Missing{{Field: "gate", Reason: ReasonUnknownGateType}}}))
			continue
		}
		r, err := t.Evaluate(ctx, q, ch, g)
		if err != nil {
			return nil, err
		}
		if !r.Passed {
			fails = append(fails, failure(ch, g, r))
		}
	}
	return fails, nil
}

func gateIDs(gs []Gate) []uuid.UUID {
	ids := make([]uuid.UUID, len(gs))
	for i, g := range gs {
		ids[i] = g.ID
	}
	return ids
}

// failure builds the gates[] element. The message is the gate's own message_i18n (actor language, then en), else the result's, else the key
// gate.<type>.default (RULE-61). missing is never nil on the wire.
func failure(ch *Change, g Gate, r Result) GateFailure {
	msg := g.MessageI18n[ch.Actor.Language]
	if msg == "" {
		msg = g.MessageI18n["en"]
	}
	if msg == "" {
		msg = r.Message
	}
	if msg == "" {
		msg = "gate." + g.Type + ".default"
	}
	m := r.Missing
	if m == nil {
		m = []Missing{}
	}
	return GateFailure{GateID: g.ID, GateType: g.Type, Message: msg, Missing: m}
}
