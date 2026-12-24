package customers

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// Consumer name and queue: a PLACEHOLDER like the counters consumer (the catalogue routes no issue event to a customers queue: lane A).
const (
	DemandConsumerName  = "customers.demand"
	DemandConsumerQueue = "events-config"
	MoveLinksKind       = "customer.demand_move_links"
)

// ExtractDemand is pure: it reads only the envelope. issue.merged moves the links of the source onto the target (and recomputes both); issue.moved (a
// team move) changes no demand value, but both teams' rows are recomputed once so the denormalised team of issue_support stays honest. ok is false for
// other event types.
func ExtractDemand(env events.Envelope) (t DemandTouch, ok bool, err error) {
	var b struct {
		Source uuid.UUID `json:"source_issue_id"`
		Target uuid.UUID `json:"target_issue_id"`
	}
	switch env.Type {
	case "issue.merged":
		if err = json.Unmarshal(env.Payload, &b); err != nil || b.Source == uuid.Nil || b.Target == uuid.Nil || b.Source == b.Target {
			return t, false, fmt.Errorf("%w: %s", ErrBadDemand, env.Type)
		}
		return DemandTouch{Merge: true, Source: b.Source, Target: b.Target, Recompute: []uuid.UUID{b.Source, b.Target}}, true, nil
	case "issue.moved":
		if env.Entity.Type != "issue" || env.Entity.ID == uuid.Nil {
			return t, false, fmt.Errorf("%w: %s", ErrBadDemand, env.Type)
		}
		return DemandTouch{Recompute: []uuid.UUID{env.Entity.ID}}, true, nil
	}
	return t, false, nil
}

// DemandConsumer follows the counters pattern: Extract is pure, the ports queue the idempotent job, Handle gets no db.Tx. EVENTUAL, not the same
// transaction as the issue merge (RULE-25 asks for the same one: a transaction-aware hook is a lane B item).
type DemandConsumer struct{ Enqueue MergeMoveEnqueuer }

var _ events.Consumer = (*DemandConsumer)(nil)

func (*DemandConsumer) Name() string  { return DemandConsumerName }
func (*DemandConsumer) Queue() string { return DemandConsumerQueue }

func (c *DemandConsumer) Handle(ctx context.Context, env events.Envelope) error {
	t, ok, err := ExtractDemand(env)
	if err != nil {
		return fmt.Errorf("%w: %w", events.ErrPermanent, err)
	}
	if !ok {
		return nil
	}
	if c.Enqueue == nil || env.ID == uuid.Nil || env.WorkspaceID == uuid.Nil {
		return ErrBadDemand
	}
	return c.Enqueue.Enqueue(ctx, env.WorkspaceID, t, env.ID.String())
}

// MoveRequestLinks is RULE-29: it moves the links of source to target inside one transaction (drops the (request, target) duplicates, then recomputes
// both). Idempotent: a source with no links is a no-op, a chained merge (the source was already merged elsewhere, links already moved) moves what is left
// and a late event recomputes only. Lock order: issue rows FOR SHARE, request rows FOR UPDATE, support rows FOR UPDATE, all ascending. The 2000 limit is
// NOT applied (pending product ruling): a merge never loses a link.
type MovePayload struct {
	Source uuid.UUID `json:"source"`
	Target uuid.UUID `json:"target"`
}

func (s *Service) MoveRequestLinks(ctx context.Context, ws, source, target uuid.UUID) error {
	if ws == uuid.Nil || source == uuid.Nil || target == uuid.Nil || source == target {
		return ErrBadDemand
	}
	for range 3 {
		err := s.db.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error { return s.moveLinks(ctx, tx, ws, source, target) })
		if err != ErrLinksChanged {
			return err
		}
	}
	return ErrLinksChanged
}

// MaxMergeChain bounds the merge chain followed at job time.
const MaxMergeChain = 16

// resolveTarget follows merged_into_issue_id from target to the issue the chain ends at (the CURRENT target: a later merge of the target moved on). A cycle or a
// chain longer than MaxMergeChain is ErrBadDemand. An issue the role cannot read ends the chain (LANE A: the privileged read).
func (s *Service) resolveTarget(ctx context.Context, tx db.Tx, ws, source, target uuid.UUID) (uuid.UUID, error) {
	seen := map[uuid.UUID]bool{source: true}
	for range MaxMergeChain {
		if seen[target] {
			return uuid.Nil, ErrBadDemand
		}
		seen[target] = true
		next, err := s.store.MergedInto(ctx, tx, ws, target)
		if err != nil {
			return uuid.Nil, err
		}
		if next == uuid.Nil {
			return target, nil
		}
		target = next
	}
	return uuid.Nil, ErrBadDemand
}

func (s *Service) moveLinks(ctx context.Context, tx db.Tx, ws, source, want uuid.UUID) error {
	target, err := s.resolveTarget(ctx, tx, ws, source, want)
	if err != nil {
		return err
	}
	pre, err := s.store.LinkRequestIDs(ctx, tx, ws, source)
	if err != nil {
		return err
	}
	pair := sortIDs([]uuid.UUID{source, target})
	if _, err = s.store.LockIssues(ctx, tx, ws, pair); err != nil {
		return err
	}
	if again, err := s.resolveTarget(ctx, tx, ws, source, want); err != nil || again != target {
		if err == nil {
			err = ErrLinksChanged // the chain moved on while the issue rows were being locked
		}
		return err
	}
	if _, err = s.store.RequestLock(ctx, tx, ws, pre); err != nil {
		return err
	}
	now, err := s.store.LinkRequestIDs(ctx, tx, ws, source)
	if err != nil {
		return err
	}
	for _, r := range now {
		if !idsHave(pre, r) {
			return ErrLinksChanged
		}
	}
	if err = s.lockSupport(ctx, tx, ws, pair); err != nil {
		return err
	}
	if _, err = s.store.MoveLinks(ctx, tx, ws, source, target); err != nil {
		return err
	}
	_, err = s.recompute(ctx, tx, ws, pair)
	return err
}

// MoveLinksHandler is the jobs.Func of customer.demand_move_links (not registered).
func (s *Service) MoveLinksHandler(ctx context.Context, run jobs.Run) error {
	var p MovePayload
	if run.Workspace == uuid.Nil || json.Unmarshal(run.Payload, &p) != nil {
		return ErrBadDemand
	}
	return s.MoveRequestLinks(ctx, run.Workspace, p.Source, p.Target)
}

// RecomputeIssues recomputes the demand of issues (a team move or a late event) in one transaction under the documented locks.
func (s *Service) RecomputeIssues(ctx context.Context, ws uuid.UUID, issues []uuid.UUID) error {
	issues = sortIDs(issues)
	return s.db.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		if _, err := s.store.LockIssues(ctx, tx, ws, issues); err != nil {
			return err
		}
		if err := s.lockSupport(ctx, tx, ws, issues); err != nil {
			return err
		}
		_, err := s.recompute(ctx, tx, ws, issues)
		return err
	})
}
