package entitlements

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	pe "github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// Deps are the collaborators of Service; Metrics is optional. Source should be the cached platform source (F00-U18 cache, RULE-4): this
// unit adds no cache of its own.
type Deps struct {
	Source  pe.Source
	Matrix  MatrixSource
	Clock   clock.Clock
	Metrics obs.Metrics
}

// Service implements Resolver over the platform Source.
type Service struct{ d Deps }

var _ Resolver = (*Service)(nil)

func New(d Deps) (*Service, error) {
	if isNil(d.Source) || isNil(d.Matrix) || isNil(d.Clock) {
		return nil, errors.New("entitlements: Source, Matrix and Clock are required")
	}
	return &Service{d: d}, nil
}

func isNil(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	return r.Kind() == reflect.Pointer && r.IsNil()
}

type loaded struct {
	snap pe.Snapshot
	l    *layers
	m    Matrix
}

func (s *Service) load(ctx context.Context, ws uuid.UUID) (loaded, error) {
	if ws == uuid.Nil {
		return loaded{}, fmt.Errorf("%w: workspace required", ErrUnavailable)
	}
	snap, err := s.d.Source.Load(ctx, ws)
	if err != nil {
		return loaded{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	m, err := s.d.Matrix.Matrix(ctx)
	if err != nil {
		return loaded{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return loaded{snap: snap, l: newLayers(snap, m.Licensable), m: m}, nil
}

// lookup returns the resolved value of key when it is known and of one of the kinds; ok is false for an unknown key or a kind mismatch.
func (s *Service) lookup(ctx context.Context, ld loaded, key string, kinds ...string) (EffectiveValue, bool) {
	k, known := ld.l.ix.canonical(key)
	if !known {
		if !isNil(s.d.Metrics) {
			s.d.Metrics.Count(ctx, MetricUnknownKey, 1)
		}
		return EffectiveValue{}, false
	}
	ev := ld.l.value(k, s.d.Clock.Now())
	for _, kind := range kinds {
		if ev.Kind == kind {
			return ev, true
		}
	}
	return EffectiveValue{}, false
}

func (s *Service) Has(ctx context.Context, ws uuid.UUID, key string) bool {
	ld, err := s.load(ctx, ws)
	if err != nil {
		return false
	}
	ev, ok := s.lookup(ctx, ld, key, "boolean")
	return ok && asBool(ev.Value)
}

func (s *Service) Limit(ctx context.Context, ws uuid.UUID, key string) (Limit, error) {
	ld, err := s.load(ctx, ws)
	if err != nil {
		return Limit{}, err
	}
	return s.limit(ctx, ld, key)
}

func (s *Service) limit(ctx context.Context, ld loaded, key string) (Limit, error) {
	ev, ok := s.lookup(ctx, ld, key, "limit", "quota")
	if !ok {
		return Limit{}, fmt.Errorf("%w: %s", ErrUnknownKey, key)
	}
	n, limited, _ := parseLimit(ev.Value)
	return Limit{Unlimited: !limited, Value: n}, nil
}

func (s *Service) Enum(ctx context.Context, ws uuid.UUID, key string) (string, error) {
	ld, err := s.load(ctx, ws)
	if err != nil {
		return "", err
	}
	ev, ok := s.lookup(ctx, ld, key, "enum")
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrUnknownKey, key)
	}
	var v string
	_ = jsonString(ev.Value, &v)
	return v, nil
}

// Effective lists every registry key once, by canonical key (RULE-2).
func (s *Service) Effective(ctx context.Context, ws uuid.UUID) (map[string]EffectiveValue, error) {
	ld, err := s.load(ctx, ws)
	if err != nil {
		return nil, err
	}
	now := s.d.Clock.Now()
	out := make(map[string]EffectiveValue, len(ld.l.ix.order))
	for _, k := range ld.l.ix.order {
		out[k] = ld.l.value(k, now)
	}
	return out, nil
}

func (s *Service) PlanKey(ctx context.Context, ws uuid.UUID) (string, error) {
	ld, err := s.load(ctx, ws)
	if err != nil {
		return "", err
	}
	if ld.snap.PlanKey == "" {
		return "", ErrNoPlan
	}
	return ld.snap.PlanKey, nil
}
