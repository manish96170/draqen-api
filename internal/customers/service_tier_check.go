package customers

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/fracindex"
)

var (
	tierKeyRE   = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)
	tierColorRE = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

const (
	codeSLAPolicyUnavailable   = "sla_policy_unavailable"
	codeSLACalendarUnavailable = "sla_calendar_unavailable"
	codeOrderExhausted         = "order_exhausted"
)

func (f *fields) tierName(path, v string) string {
	v = strings.TrimSpace(v)
	if n := utf8.RuneCountInString(v); n < 1 {
		f.add(path, "required", "Required.")
	} else if n > MaxTierNameLen {
		f.add(path, "too_long", "At most 60 characters.")
	}
	return v
}

func (f *fields) tierColor(c *string) {
	if c != nil && !tierColorRE.MatchString(*c) {
		f.add("color", "invalid", "A color like #1A2B3C.")
	}
}

// ValidateTierCreate checks a create: key and name are required, the key is immutable afterwards.
func ValidateTierCreate(in TierInput) (TierInput, error) {
	var f fields
	if in.Key == nil || !tierKeyRE.MatchString(*in.Key) {
		f.add("key", "invalid", "Lower-case letters, digits and underscore, 1 to 40.")
	}
	if in.Name == nil {
		f.add("name", "required", "Required.")
	} else {
		n := f.tierName("name", *in.Name)
		in.Name = &n
	}
	f.tierColor(in.Color.Val)
	return in, f.err()
}

// ValidateTierUpdate checks a patch of the tier named by Ref (uuid or key).
func ValidateTierUpdate(in TierInput) (TierInput, error) {
	var f fields
	if in.Ref == "" || len(in.Ref) > 255 {
		f.add("tier_id", "invalid", "A uuid or a key.")
	}
	if in.ExpectedVersion != nil && *in.ExpectedVersion < 1 {
		f.add("expected_version", "invalid", "At least 1.")
	}
	if in.Name != nil {
		n := f.tierName("name", *in.Name)
		in.Name = &n
	}
	if in.Key != nil && !tierKeyRE.MatchString(*in.Key) {
		f.add("key", "invalid", "Lower-case letters, digits and underscore, 1 to 40.")
	}
	f.tierColor(in.Color.Val)
	return in, f.err()
}

// checkPins refuses an SLA policy or calendar that is not a row of the workspace (a foreign key would refuse it too, with no field path).
func (s *Service) checkPins(ctx context.Context, tx db.Tx, ws uuid.UUID, policy, calendar *uuid.UUID) error {
	if policy != nil {
		if ok, err := s.store.PolicyUsable(ctx, tx, ws, *policy); err != nil || !ok {
			if err == nil {
				err = fieldErr("sla_policy_id", codeSLAPolicyUnavailable, "The SLA policy does not exist.")
			}
			return err
		}
	}
	if calendar != nil {
		if ok, err := s.store.CalendarUsable(ctx, tx, ws, *calendar); err != nil || !ok {
			if err == nil {
				err = fieldErr("sla_calendar_id", codeSLACalendarUnavailable, "The calendar does not exist.")
			}
			return err
		}
	}
	return nil
}

// sortKeyBefore is the fractional sort key that places a tier just before another (nil: at the end), self left out of the neighbours.
func (s *Service) sortKeyBefore(ctx context.Context, tx db.Tx, ws, self uuid.UUID, before *uuid.UUID) (string, error) {
	lo, hi := "", ""
	if before == nil {
		last, err := s.store.TierLastKey(ctx, tx, ws)
		if err != nil {
			return "", err
		}
		lo = last
	} else {
		if *before == self {
			return "", fieldErr("before_id", "invalid", "A tier cannot go before itself.")
		}
		l, h, ok, err := s.store.TierGap(ctx, tx, ws, *before, self)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", fieldErr("before_id", "invalid", "Not a live tier.")
		}
		lo, hi = l, h
	}
	k, err := fracindex.TryBetween(lo, hi)
	if err != nil {
		return "", fieldErr("before_id", codeOrderExhausted, "The tier order needs a rebalance.")
	}
	return k, nil
}
