package customers

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

// CostLevel maps a planner estimate to the level of RULE-51: above 100,000 rows slow, above 1,000,000 refused (equal values stay in the lower level).
func CostLevel(rows int64) string {
	switch {
	case rows > CostRefusedRows:
		return CostRefused
	case rows > CostSlowRows:
		return CostSlow
	}
	return CostOK
}

// filterCost compiles the validated filter (dry run) and asks the planner for its estimate over the customer's issues.
func (s *Service) filterCost(ctx context.Context, tx db.Querier, ws, customer uuid.UUID, filter json.RawMessage, maxCost float64) (FilterCost, error) {
	if s.opt.Compiler == nil {
		return FilterCost{}, ErrNoFilterCompiler
	}
	f, err := s.opt.Compiler.Fragment(ctx, tx, ws, filter, "i")
	if err != nil {
		return FilterCost{}, fieldErr("visibility_filter", CodeInvalidFilter, "The filter cannot be compiled.")
	}
	n, err := s.store.ExplainRows(ctx, tx, ws, customer, f)
	if err != nil {
		return FilterCost{}, err
	}
	return costOf(n, maxCost), nil
}

// costOf maps an estimate to a level: the row levels of RULE-51, and refused when the planner's total cost passes the ceiling (few rows can still be slow).
func costOf(e PlanEstimate, maxCost float64) FilterCost {
	c := FilterCost{Level: CostLevel(e.Rows), EstimatedRows: e.Rows}
	if maxCost > 0 && e.Cost > maxCost {
		c.Level = CostRefused
	}
	return c
}

// previewLimiter is a per-member sliding window of previews (setting-backed limit, default 10 a minute). It is per process: with N processes the real
// limit is up to N times higher; a shared limiter needs the platform rate limiter (lane A). Idle members are dropped on a sweep.
type previewLimiter struct {
	mu   sync.Mutex
	seen map[uuid.UUID][]time.Time
}

// allow records a preview and reports it, or says how long to wait.
func (l *previewLimiter) allow(member uuid.UUID, limit int, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.seen == nil {
		l.seen = map[uuid.UUID][]time.Time{}
	}
	if len(l.seen) > 256 {
		for m, ts := range l.seen {
			if len(ts) == 0 || now.Sub(ts[len(ts)-1]) >= time.Minute {
				delete(l.seen, m)
			}
		}
	}
	keep := l.seen[member][:0]
	for _, t := range l.seen[member] {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	if len(keep) >= limit {
		l.seen[member] = keep
		return false, time.Minute - now.Sub(keep[0])
	}
	l.seen[member] = append(keep, now)
	return true, 0
}

func (s *Service) compile(ctx context.Context, q db.Querier, c Customer, filter json.RawMessage) (sqlb.Fragment, error) {
	if s.opt.Compiler == nil {
		return nil, ErrNoFilterCompiler
	}
	return s.opt.Compiler.Fragment(ctx, q, c.WorkspaceID, filter, "i")
}
