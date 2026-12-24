package customers

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// snapshot is the stored customers.health_signals (data-model 05 3.2.2, schema_version 1).
type snapshot struct {
	SchemaVersion int                          `json:"schema_version"`
	ComputedAt    string                       `json:"computed_at"`
	WindowDays    int                          `json:"window_days"`
	Signals       map[string]ExplainSignalView `json:"signals"`
	Missing       []string                     `json:"missing"`
	FXVersion     *string                      `json:"fx_version,omitempty"`
}

// ExplainHealth is explainCustomerHealth (customer.read on that customer, through the visibility composer like getCustomer). It returns STORED data only and
// never recomputes: a workspace with health disabled gets {"enabled": false}; an enabled one with nothing computed yet gets enabled and no more.
func (s *Service) ExplainHealth(ctx context.Context, actor reqctx.Actor, ref string) (out HealthExplain, err error) {
	ws, err := wsOf(actor)
	if err != nil {
		return out, err
	}
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	if ref == "" || len(ref) > 255 {
		return out, fieldErr("customer_id", "invalid", "A uuid or a slug.")
	}
	err = s.db.Read(reqctx.WithActor(ctx, actor), func(ctx context.Context, q db.Querier) error {
		c, err := s.store.Get(ctx, q, s.vis, actor, ref)
		if err != nil {
			return err
		}
		cfg, err := loadHealthConfig(ctx, q, ws)
		if err != nil || !cfg.Config.Enabled {
			return err
		}
		st, err := loadStoredHealth(ctx, q, ws, c.ID)
		if err != nil {
			return err
		}
		out, err = explainOf(st)
		return err
	})
	return out, err
}

// explainOf is the separate view struct of the stored row: only the keys of the contract.
func explainOf(st storedHealth) (HealthExplain, error) {
	out := HealthExplain{Enabled: true, Score: st.Score, Band: st.Band, ComputedAt: st.ComputedAt}
	if len(st.Signals) == 0 {
		return out, nil
	}
	var sn snapshot
	dec := json.NewDecoder(bytes.NewReader(st.Signals))
	dec.UseNumber()
	if err := dec.Decode(&sn); err != nil {
		return out, err
	}
	w := sn.WindowDays
	out.WindowDays, out.Signals, out.Missing, out.FXVersion = &w, sn.Signals, nonNilStrings(sn.Missing), sn.FXVersion
	return out, nil
}
