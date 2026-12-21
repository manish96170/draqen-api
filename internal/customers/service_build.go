package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// build resolves everything a create needs from the database (default tier, owner and tier checks, free name and slug) and returns the row to insert.
func (s *Service) build(ctx context.Context, tx db.Tx, ws uuid.UUID, in CreateInput) (Customer, error) {
	tier := in.TierID
	if tier == nil {
		d, err := s.store.DefaultTier(ctx, tx, ws)
		if err != nil {
			return Customer{}, err
		}
		tier = d
	} else if err := s.checkTier(ctx, tx, ws, *tier); err != nil {
		return Customer{}, err
	}
	if err := s.checkOwner(ctx, tx, ws, in.OwnerID); err != nil {
		return Customer{}, err
	}
	if taken, err := s.store.NameTaken(ctx, tx, ws, in.Name, uuid.Nil); err != nil || taken {
		if err == nil {
			err = NameTaken()
		}
		return Customer{}, err
	}
	slug, err := s.freeSlug(ctx, tx, ws, in.Slug, in.Name, uuid.Nil)
	if err != nil {
		return Customer{}, err
	}
	c := Customer{ID: s.newID(), WorkspaceID: ws, Name: in.Name, Slug: slug, Status: in.Status, TierID: tier, OrganizationID: in.OrganizationID, OwnerID: in.OwnerID,
		Description: in.Description, WebsiteURL: in.WebsiteURL, ContractPlan: in.ContractPlan, ContractStart: in.ContractStart, ContractEnd: in.ContractEnd,
		ARRCents: in.ARRCents, Currency: in.Currency}
	return c, s.rebase(ctx, tx, &c)
}

// rebase maintains arr_base_cents (F14 8.4): the ARR itself when its currency is the workspace currency, else null until the rebase job
// (F14-U-10) sets it; a cleared ARR clears it too.
func (s *Service) rebase(ctx context.Context, tx db.Tx, c *Customer) error {
	c.ARRBaseCents, c.ARRBaseFX = nil, nil
	if c.ARRCents == nil || c.Currency == nil {
		return nil
	}
	base, err := s.baseCurrency(ctx, tx, c.WorkspaceID)
	if err != nil {
		return err
	}
	if *c.Currency == base {
		v := *c.ARRCents
		c.ARRBaseCents = &v
	}
	return nil
}

func (s *Service) checkTier(ctx context.Context, tx db.Tx, ws, tier uuid.UUID) error {
	ok, err := s.store.TierUsable(ctx, tx, ws, tier)
	if err != nil {
		return err
	}
	if !ok {
		return unprocessable("tier_id", CodeTierUnavailable, "customers.error.tier_unavailable", "The tier does not exist or is archived.")
	}
	return nil
}

func (s *Service) checkOwner(ctx context.Context, tx db.Tx, ws uuid.UUID, owner *uuid.UUID) error {
	if owner == nil {
		return nil
	}
	ok, err := s.store.OwnerInternal(ctx, tx, ws, *owner)
	if err != nil {
		return err
	}
	if !ok {
		return unprocessable("owner_id", CodeOwnerNotInternal, KeyOwnerNotInternal, "The owner must be an active internal member.")
	}
	return nil
}

// freeSlug is the slug of RULE-1: the given one (409 when a live customer holds it) or the first free of the name's candidates.
func (s *Service) freeSlug(ctx context.Context, tx db.Tx, ws uuid.UUID, given, name string, self uuid.UUID) (string, error) {
	if given != "" && !reserved[given] {
		taken, err := s.store.SlugsTaken(ctx, tx, ws, []string{given}, self)
		if err != nil {
			return "", err
		}
		if taken[given] {
			return "", SlugTaken()
		}
		return given, nil
	}
	base := given
	if base == "" {
		base = Slugify(name)
	}
	cands := slugCandidates(base, slugProbes)
	taken, err := s.store.SlugsTaken(ctx, tx, ws, cands, self)
	if err != nil {
		return "", err
	}
	for _, c := range cands {
		if !taken[c] {
			return c, nil
		}
	}
	return "", SlugTaken()
}
