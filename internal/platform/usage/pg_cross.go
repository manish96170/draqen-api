package usage

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// crossSpec is one rule of one period touched by a batch, with its limit read before the transaction opened.
type crossSpec struct {
	ws     uuid.UUID
	rule   Rule
	limit  int64
	period time.Time
}

type specsKey struct{}

// specsFrom returns the rules of workspace ws that the meter handed to this flush.
func specsFrom(ctx context.Context, ws uuid.UUID) []crossSpec {
	all, _ := ctx.Value(specsKey{}).([]crossSpec)
	var out []crossSpec
	for _, sp := range all {
		if sp.ws == ws {
			out = append(out, sp)
		}
	}
	return out
}

// limitChecked is implemented by an entitlement service that can report a read failure (entitlements.Engine).
type limitChecked interface {
	LimitChecked(ctx context.Context, ws uuid.UUID, key string) (int64, bool, error)
}

// limitOf reads one limit. An unreadable limit is an error (the flush must not commit counters without a crossing record); a Service that
// has no error channel keeps Service.Limit, whose failure value (0, true) is skipped like any non-positive limit.
func (m *Buffered) limitOf(ctx context.Context, ws uuid.UUID, key string) (int64, bool, error) {
	if lc, ok := m.d.Limits.(limitChecked); ok {
		return lc.LimitChecked(ctx, ws, key)
	}
	n, limited := m.d.Limits.Limit(ctx, ws, key)
	return n, limited, nil
}

// crossSpecs resolves, before the flush transaction opens, the limit of every rule the rows touch (cached by the entitlement engine, and
// never read inside the tenant transaction). An unlimited or non-positive limit yields no spec; a read error is returned.
func (m *Buffered) crossSpecs(ctx context.Context, rows []Row) ([]crossSpec, error) {
	var out []crossSpec
	seen := map[tkey]bool{}
	for _, r := range rows {
		for _, rule := range m.d.Rules {
			k := tkey{r.Workspace, rule.Resource, r.Period, ""}
			if !slices.Contains(rule.Metrics, r.Metric) || seen[k] {
				continue
			}
			seen[k] = true
			limit, limited, err := m.limitOf(ctx, r.Workspace, rule.Key)
			if err != nil {
				m.count(ctx, "usage_limit_unreadable", 1)
				return nil, err
			}
			if limited && limit > 0 {
				out = append(out, crossSpec{r.Workspace, rule, limit, r.Period})
			}
		}
	}
	return out, nil
}

// RulePlan is the limit of the rule_runs rule of one workspace, read before the exact-path transaction opens.
type RulePlan struct{ specs []crossSpec }

// PlanRules reads the limits the exact path needs; call it BEFORE opening the transaction that calls AddRulesInTx. An unreadable limit is an
// error: the caller must not commit counts it cannot evaluate.
func (m *Buffered) PlanRules(ctx context.Context, ws uuid.UUID) (RulePlan, error) {
	var p RulePlan
	for _, rule := range m.d.Rules {
		if !slices.Contains(rule.Metrics, "rule_evaluations") {
			continue
		}
		limit, limited, err := m.limitOf(ctx, ws, rule.Key)
		if err != nil {
			m.count(ctx, "usage_limit_unreadable", 1)
			return RulePlan{}, err
		}
		if limited && limit > 0 {
			p.specs = append(p.specs, crossSpec{ws, rule, limit, time.Time{}})
		}
	}
	return p, nil
}

// behaviorOf is what a reached limit does (usage_events.behavior, events.md 3.23): rules pause, API traffic is throttled, the rest is blocked.
func behaviorOf(resource string) string {
	switch resource {
	case "rule_runs":
		return "paused"
	case "api_requests":
		return "throttled"
	}
	return "blocked"
}

// stageCrossings runs in the counter transaction: it reads the stored total (which includes this batch), inserts each reached step into
// usage_events (idempotent on workspace, metric, period, kind) and stages the event only for a row that was inserted, so a step is announced
// once however often it is evaluated and a rollback removes the row and the event together.
func stageCrossings(ctx context.Context, tx db.Tx, ws uuid.UUID, specs []crossSpec) error {
	specs = slices.Clone(specs)
	slices.SortFunc(specs, func(a, b crossSpec) int {
		return cmp.Or(strings.Compare(a.rule.Resource, b.rule.Resource), a.period.Compare(b.period))
	})
	var u *events.Unit
	for _, sp := range specs {
		per := sp.period.Format("2006-01-02")
		// Two flushes adding to different component metrics of one limit (ai_tokens_in, ai_tokens_out) each see only their own uncommitted
		// rows under READ COMMITTED: they are serialised per (workspace, resource, period), taken in one global order, before the read.
		if err := execSQL(ctx, tx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "usage.cross:"+ws.String()+":"+sp.rule.Resource+":"+per); err != nil {
			return err
		}
		var used int64
		err := scanSQL(ctx, tx, `SELECT least(coalesce(sum(value::numeric), 0), 9223372036854775807)::bigint FROM usage_counters
			WHERE workspace_id = $1 AND metric = ANY($2) AND period_start = $3::date AND dimension = $4`,
			[]any{ws, sp.rule.Metrics, per, sp.rule.Dimension}, &used)
		if err != nil {
			return err
		}
		for _, kind := range steps {
			if !reached(used, sp.limit, pct[kind]) {
				continue
			}
			c := Crossing{ws, sp.rule.Resource, sp.period, kind, used, sp.limit}
			var id uuid.UUID
			err := scanSQL(ctx, tx, `INSERT INTO usage_events (workspace_id, metric, period_start, kind, used, limit_value, behavior)
				VALUES ($1, $2, $3::date, $4, $5, $6, $7) ON CONFLICT (workspace_id, metric, period_start, kind) DO NOTHING RETURNING id`,
				[]any{ws, sp.rule.Key, per, kind, used, sp.limit, behaviorOf(sp.rule.Resource)}, &id)
			if isNoRows(err) {
				continue
			}
			if err != nil {
				return err
			}
			if u == nil {
				u = events.From(tx)
			}
			if err := u.Emit(ctx, crossingEvent(c)); err != nil {
				return err
			}
		}
	}
	return nil
}

func crossingEvent(c Crossing) events.Event {
	p := map[string]any{"v": 1, "resource": c.Resource, "used": c.Used, "limit": c.Limit, "period": c.Period.Format("2006-01-02")}
	ev := events.Event{Type: "usage.limit_warning", Entity: events.EntityRef{Type: "workspace", ID: c.Workspace}, Payload: p,
		Audience: events.Audience{Internal: true}, IdempotencyKey: c.IdempotencyKey()}
	if c.Kind == "limit_reached" {
		ev.Type, p["behavior"] = "usage.limit_reached", behaviorOf(c.Resource)
		ev.Audit = &events.AuditRow{Level: "log", Outcome: "success", Target: ev.Entity}
		return ev
	}
	p["pct"] = pct[c.Kind]
	return ev
}
