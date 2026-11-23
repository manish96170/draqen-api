package authz

import (
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/settings"
)

func settingsKey(k string) settings.Key { return settings.Key(k) }

func settingsCtx(team, user uuid.UUID) settings.Context {
	return settings.Context{TeamID: team, UserID: user}
}

// ceiling is step 3: the member type of the membership (never of a role, grant, key or elevation) must be in the atom's set.
func (r *run) ceiling() (Decision, bool) {
	r.step("3.ceiling")
	if !slices.Contains(r.info.MemberTypes, r.as.MemberType) {
		return r.deny("member_type_ceiling"), true
	}
	return Decision{}, false
}
