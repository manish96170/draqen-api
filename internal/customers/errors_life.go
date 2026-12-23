package customers

import "github.com/manish96170/draqen-api/internal/platform/apperr"

// Problem codes of tiers, archive, restore and delete (F14 RULE-2, RULE-4, RULE-5).
const (
	CodeActiveMembers   = "has_active_members"
	CodeConfirmName     = "confirm_name_mismatch"
	CodeTierKeyTaken    = "tier_key_taken"
	CodeTierArchived    = "tier_archived"
	CodeMoveRequired    = "move_customers_required"
	CodeKeyImmutable    = "key_immutable"
	KeyActiveMembers    = "customers.error.has_active_members"
	KeyTierNotFound     = "customers.error.tier_not_found"
	KeyTierKeyTaken     = "customers.error.tier_key_taken"
	KeyTierArchived     = "customers.error.tier_archived"
	KeyMoveRequired     = "customers.error.move_customers_required"
	KeyConfirmName      = "customers.error.confirm_name_mismatch"
	KeyTierVersionStale = "customers.error.tier_version_conflict"
)

// ActiveMembers is the 409 of RULE-5: a delete while a contact is active or invited.
func ActiveMembers() *apperr.Error { return conflictCode(CodeActiveMembers, KeyActiveMembers) }

// ConfirmNameMismatch is the 422 of RULE-5: confirm_name is not the name.
func ConfirmNameMismatch() *apperr.Error {
	return unprocessable("confirm_name", CodeConfirmName, KeyConfirmName, "confirm_name must equal the customer name.")
}

// TierNotFound is the 404 of a tier that is absent.
func TierNotFound() *apperr.Error {
	e := apperr.NotFound("tier")
	e.MessageKey = KeyTierNotFound
	return e
}

func TierKeyTaken() *apperr.Error { return conflictCode(CodeTierKeyTaken, KeyTierKeyTaken) }

// TierArchived is the 409 of a write to a tier that is archived.
func TierArchived() *apperr.Error { return conflictCode(CodeTierArchived, KeyTierArchived) }

// MoveRequired is the 422 of archiveTier: customers still name the tier and move_customers_to was not sent.
func MoveRequired() *apperr.Error {
	return unprocessable("move_customers_to", CodeMoveRequired, KeyMoveRequired, "Customers still use this tier; send move_customers_to.")
}

// TierVersionConflict is the 409 of a stale expected_version; current is the tier view, nil when the actor may not read it.
func TierVersionConflict(current any) *apperr.Error {
	e := apperr.Conflict(current)
	e.MessageKey = KeyTierVersionStale
	return e
}
