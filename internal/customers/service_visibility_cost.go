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
func (s *Service) filterCost(ctx context.Context, tx db.Querier, ws, customer uuid.UUID, filter json.RawMessage) (FilterCost, error) {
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
	return FilterCost{Level: CostLevel(n), EstimatedRows: n}, nil
}

// previewLimiter is a per-member sliding window of previews (setting-backed limit, default 10 a minute).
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
