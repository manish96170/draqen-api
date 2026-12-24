package customers

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// HealthAPI is the health part of the customer interface (handlers are not wired).
type HealthAPI interface {
	GetHealthConfig(ctx context.Context, actor reqctx.Actor) (HealthConfigView, error)
	PutHealthConfig(ctx context.Context, actor reqctx.Actor, in HealthConfigInput) (HealthPutView, error)
	ExplainHealth(ctx context.Context, actor reqctx.Actor, ref string) (HealthExplain, error)
}

var _ HealthAPI = (*Service)(nil)

func configView(c StoredHealthConfig) HealthConfigView {
	cfg := c.Config
	n := func(i int) json.Number { return json.Number(numText(cfg.Weights[i])) }
	return HealthConfigView{IsEnabled: cfg.Enabled, WindowDays: cfg.WindowDays, Bands: HealthBandsInput{HealthyMin: cfg.Bands.HealthyMin, WatchMin: cfg.Bands.WatchMin},
		Weights:      HealthWeightsView{OpenEscalations: n(0), SLABreaches: n(1), CSAT: n(2), TicketVolumeTrend: n(3)},
		SignalParams: json.RawMessage(c.ParamsRaw), RecomputeCron: cfg.Cron, Version: cfg.Version}
}

// GetHealthConfig is getHealthConfig (customer.read, some grant at all, as the tiers); an absent row is the disabled defaults at version 0.
func (s *Service) GetHealthConfig(ctx context.Context, actor reqctx.Actor) (out HealthConfigView, err error) {
	ws, err := wsOf(actor)
	if err != nil {
		return out, err
	}
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	err = s.db.Read(reqctx.WithActor(ctx, actor), func(ctx context.Context, q db.Querier) error {
		if err := s.requireTierRead(ctx, actor); err != nil {
			return err
		}
		c, err := loadHealthConfig(ctx, q, ws)
		out = configView(c)
		return err
	})
	return out, err
}

// PutHealthConfig is putHealthConfig (customer.health.manage). LOCK ORDER: the health config lock EXCLUSIVE (service_tier_lock.go), then the config
// row, the event and the jobs; no customer row is locked here. A stale expected_version is 409 with the current config, shown only to a reader (the same
// decision as GET); an unchanged configuration is a no-op. Enabling queues the full workspace recompute; disabling queues the clearing of every health_*
// column, both pinned to the new config version.
func (s *Service) PutHealthConfig(ctx context.Context, actor reqctx.Actor, in HealthConfigInput) (out HealthPutView, err error) {
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		if err := s.authz.Require(ctx, actor, AtomHealthManage, authz.Scope{}, false); err != nil {
			return err
		}
		d, err := validateHealthInput(in)
		if err != nil {
			return err
		}
		canRead, err := s.canReadFX(ctx, actor)
		if err != nil {
			return err
		}
		out, err = s.putHealth(ctx, tx, ws, in, d, canRead)
		return err
	})
	return out, err
}

func (s *Service) putHealth(ctx context.Context, tx db.Tx, ws uuid.UUID, in HealthConfigInput, d healthDraft, canRead bool) (HealthPutView, error) {
	if err := lockHealth(ctx, tx, ws, false); err != nil {
		return HealthPutView{}, err
	}
	old, err := loadHealthConfig(ctx, tx, ws)
	if err != nil {
		return HealthPutView{}, err
	}
	if in.ExpectedVersion != nil && *in.ExpectedVersion != old.Config.Version {
		var cur any
		if canRead {
			cur = configView(old)
		}
		return HealthPutView{}, VersionConflict(cur)
	}
	if sameHealth(old, d) {
		return putView(old, canRead), nil
	}
	id, v, err := saveHealthConfig(ctx, tx, ws, s.newID(), d)
	if err != nil {
		return HealthPutView{}, err
	}
	saved := StoredHealthConfig{ID: id, Config: d.cfg, ParamsRaw: d.paramsRaw}
	saved.Config.Version = v
	if err = s.queueHealthJob(ctx, tx, ws, old.Config, saved.Config); err != nil {
		return HealthPutView{}, err
	}
	snap := HealthConfigSnap{IsEnabled: d.cfg.Enabled, WindowDays: d.cfg.WindowDays, Weights: d.weights, Bands: d.bands, RecomputeCron: d.cfg.Cron}
	ev := EventHealthConfigUpdated(id, v, snap, changedHealth(old, d))
	if err = emitAll(ctx, tx, []events.Event{ev}); err != nil {
		return HealthPutView{}, err
	}
	return putView(saved, canRead), nil
}

// queueHealthJob queues what a saved configuration needs, in the transaction of the save: enabling, and any change of an enabled configuration (window,
// weights, bands or parameters change every score), queue the full recompute; disabling queues the clearing. Both are keyed by the config version, which
// never repeats, and pinned to it.
func (s *Service) queueHealthJob(ctx context.Context, tx db.Tx, ws uuid.UUID, old, cur HealthConfig) error {
	mode := HealthModeWorkspace
	switch {
	case !cur.Enabled && !old.Enabled:
		return nil
	case !cur.Enabled:
		mode = HealthModeClear
	}
	p := HealthPayload{Mode: mode, ConfigVersion: cur.Version, Trigger: "config"}
	key := HealthRecomputeKind + ":" + ws.String() + ":cfg:" + itoa(cur.Version)
	_, err := s.enqueue()(ctx, tx, HealthRecomputeKind, p, jobs.JobOpts{DedupeKey: key, GroupKey: HealthRecomputeKind + ":" + ws.String()})
	return err
}

func putView(c StoredHealthConfig, canRead bool) HealthPutView {
	out := HealthPutView{IsEnabled: c.Config.Enabled, Version: c.Config.Version}
	if canRead {
		v := configView(c)
		out.HealthConfigView = &v
	}
	return out
}
