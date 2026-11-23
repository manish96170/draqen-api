package tenantkms

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// dek returns a copy of the plain data key of gen. The caller zeroes it. Every call validates the context, the placement and the KEK
// before it looks at the cache, and a cached key is served only while the shared store still shows the company as not shredded
// (checked on every use, or at most Config.Revalidate ago). A store failure fails closed.
func (s *Service) dek(ctx context.Context, p tenancy.Placement, gen int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, &ports.Error{Kind: ports.KindTimeout, Port: "tenantkms", Op: "dek", Cause: err}
	}
	if p.WorkspaceID == uuid.Nil {
		return nil, ports.Invalid("tenantkms", "dek", "workspace id")
	}
	kek, err := s.kek(p)
	if err != nil {
		return nil, err
	}
	if s.isShredded(p) {
		return nil, ErrShredded
	}
	ck := cacheKey(p.WorkspaceID, gen, p.Epoch, kek)
	now := s.cfg.Clock.Now()
	k, checked, ok, err := s.cache.get(ck, now)
	if err != nil {
		return nil, err
	}
	if ok {
		if s.cfg.Revalidate > 0 && !now.Before(checked) && now.Sub(checked) < s.cfg.Revalidate {
			return k, nil
		}
		if err := s.revalidate(ctx, p, gen); err != nil {
			clear(k)
			return nil, err
		}
		s.cache.touch(ck, now)
		return k, nil
	}
	return s.load(ctx, p, gen, ck)
}

// revalidate reads the shared record and refuses a shredded company or a missing generation.
func (s *Service) revalidate(ctx context.Context, p tenancy.Placement, gen int) error {
	rec, err := s.cfg.Store.Load(ctx, p.WorkspaceID)
	if err != nil {
		return safe("Load", err)
	}
	if rec.Shredded {
		s.markShredded(p)
		return ErrShredded
	}
	if _, ok := rec.Wrapped[gen]; !ok {
		return ErrUnknownGen
	}
	return nil
}

// load unwraps the key and publishes it to the cache only if no shred or rotation wiped the workspace meanwhile (fence token) and the
// store still shows the company as not shredded after the slow unwrap.
func (s *Service) load(ctx context.Context, p tenancy.Placement, gen int, ck string) ([]byte, error) {
	tok := s.cache.token(p.WorkspaceID)
	rec, err := s.mutate(ctx, p, false, nil)
	if err != nil {
		return nil, err
	}
	w, ok := rec.Wrapped[gen]
	if !ok {
		return nil, ErrUnknownGen
	}
	aad, err := Context{WorkspaceID: p.WorkspaceID, Purpose: ReservedPurpose, Gen: gen}.Encode()
	if err != nil {
		return nil, err
	}
	k, err := s.cfg.Box.Unwrap(ctx, rec.KEK, w, aad)
	if err != nil {
		return nil, safe("Unwrap", err)
	}
	if err := s.revalidate(ctx, p, gen); err != nil {
		clear(k)
		return nil, err
	}
	now := s.cfg.Clock.Now()
	err = s.cache.put(ck, p.WorkspaceID, k, now.Add(s.cfg.TTL), now, tok)
	if errors.Is(err, errFenced) {
		if s.isShredded(p) {
			clear(k)
			return nil, ErrShredded
		}
		return k, nil
	}
	if err != nil {
		clear(k)
		return nil, err
	}
	s.startJanitor()
	return k, nil
}
