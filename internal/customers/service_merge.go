package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func differs[T comparable](a, b *T) bool {
	return a == nil != (b == nil) || a != nil && *a != *b
}

// merge copies the sent fields onto c and returns the names that actually change. Checks that need the database run only for a field that changes.
func (s *Service) merge(ctx context.Context, tx db.Tx, c *Customer, in UpdateInput) ([]string, error) {
	var ch []string
	mark := func(name string, did bool) {
		if did {
			ch = append(ch, name)
		}
	}
	if err := s.mergeIdentity(ctx, tx, c, in, mark); err != nil {
		return nil, err
	}
	if err := s.mergeRefs(ctx, tx, c, in, mark); err != nil {
		return nil, err
	}
	mark("description", in.Description.Set && !sameDescription(c.Description, in.Description.Val))
	c.Description = orKeep(in.Description, c.Description)
	mark("website_url", in.WebsiteURL.Set && differs(c.WebsiteURL, in.WebsiteURL.Val))
	c.WebsiteURL = orKeep(in.WebsiteURL, c.WebsiteURL)
	mark("logo_file_id", in.LogoFileID.Set && differs(c.LogoFileID, in.LogoFileID.Val))
	c.LogoFileID = orKeep(in.LogoFileID, c.LogoFileID)
	if err := mergeContract(c, in, mark); err != nil {
		return nil, err
	}
	return ch, nil
}

func (s *Service) mergeIdentity(ctx context.Context, tx db.Tx, c *Customer, in UpdateInput, mark func(string, bool)) error {
	if in.Name != nil && *in.Name != c.Name {
		taken, err := s.store.NameTaken(ctx, tx, c.WorkspaceID, *in.Name, c.ID)
		if err != nil || taken {
			if err == nil {
				err = NameTaken()
			}
			return err
		}
		c.Name = *in.Name
		mark("name", true)
	}
	if in.Slug != nil && *in.Slug != c.Slug {
		if reserved[*in.Slug] {
			return fieldErr("slug", "reserved", "Reserved word.")
		}
		taken, err := s.store.SlugsTaken(ctx, tx, c.WorkspaceID, []string{*in.Slug}, c.ID)
		if err != nil || taken[*in.Slug] {
			if err == nil {
				err = SlugTaken()
			}
			return err
		}
		c.Slug = *in.Slug
		mark("slug", true)
	}
	if in.Status != nil && *in.Status != c.Status {
		if c.ArchivedAt != nil || c.Status == StatusArchived {
			return Archived()
		}
		c.Status = *in.Status
		mark("status", true)
	}
	return nil
}

func (s *Service) mergeRefs(ctx context.Context, tx db.Tx, c *Customer, in UpdateInput, mark func(string, bool)) error {
	if in.Tier.Set && differs[uuid.UUID](c.TierID, in.Tier.Val) {
		if in.Tier.Val != nil {
			if err := s.checkTier(ctx, tx, c.WorkspaceID, *in.Tier.Val); err != nil {
				return err
			}
		}
		c.TierID = in.Tier.Val
		mark("tier_id", true)
	}
	if in.Owner.Set && differs[uuid.UUID](c.OwnerID, in.Owner.Val) {
		if err := s.checkOwner(ctx, tx, c.WorkspaceID, in.Owner.Val); err != nil {
			return err
		}
		c.OwnerID = in.Owner.Val
		mark("owner_id", true)
	}
	mark("sla_policy_id", in.SLAPolicy.Set && differs[uuid.UUID](c.SLAPolicyID, in.SLAPolicy.Val))
	c.SLAPolicyID = orKeep(in.SLAPolicy, c.SLAPolicyID)
	mark("sla_calendar_id", in.SLACalendar.Set && differs[uuid.UUID](c.SLACalendarID, in.SLACalendar.Val))
	c.SLACalendarID = orKeep(in.SLACalendar, c.SLACalendarID)
	return nil
}

// mergeContract applies the financial fields and re-checks RULE-3 on the merged row: the pair, the period and the currency code.
func mergeContract(c *Customer, in UpdateInput, mark func(string, bool)) error {
	if !in.ARRCents.Set && !in.Currency.Set && !in.ContractPlan.Set && !in.ContractStart.Set && !in.ContractEnd.Set {
		return nil
	}
	mark("contract_plan", in.ContractPlan.Set && differs(c.ContractPlan, in.ContractPlan.Val))
	mark("contract_start", in.ContractStart.Set && differs(c.ContractStart, in.ContractStart.Val))
	mark("contract_end", in.ContractEnd.Set && differs(c.ContractEnd, in.ContractEnd.Val))
	mark("arr_cents", in.ARRCents.Set && differs(c.ARRCents, in.ARRCents.Val))
	mark("currency", in.Currency.Set && differs(c.Currency, in.Currency.Val))
	c.ContractPlan, c.ContractStart, c.ContractEnd = orKeep(in.ContractPlan, c.ContractPlan), orKeep(in.ContractStart, c.ContractStart), orKeep(in.ContractEnd, c.ContractEnd)
	c.ARRCents, c.Currency = orKeep(in.ARRCents, c.ARRCents), orKeep(in.Currency, c.Currency)
	var f fields
	f.money(c.ARRCents, c.Currency)
	f.period(c.ContractStart, c.ContractEnd)
	return f.err()
}
