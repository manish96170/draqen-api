package translation

import (
	"errors"
	"fmt"
)

// Errors of the service. They carry no text of the content. Cap refusals are *apperr.Error with code cost_exceeded (see Budget.Reserve).
var (
	ErrNotFound           = errors.New("translation: content not found")
	ErrForbidden          = errors.New("translation: not allowed")
	ErrDisabled           = errors.New("translation: switched off for this workspace")
	ErrSameLanguage       = errors.New("translation: source and target language are the same")
	ErrTargetLangDisabled = errors.New("translation: target language is not enabled")
	ErrBadLanguage        = errors.New("translation: no provider supports the language pair")
	ErrPrivacyBlocked     = errors.New("translation: blocked by the privacy setting")
	ErrProviderUnavail    = errors.New("translation: no provider could serve the request")
	ErrTooLargeInput      = errors.New("translation: content exceeds the per-call limit")
	ErrNoLoader           = errors.New("translation: no loader for this content kind")
	ErrBadInput           = errors.New("translation: invalid input")
	ErrConflict           = errors.New("translation: content version changed")
)

// ConflictError is returned when ExpectedVersion differs from the loaded content version (RULE-26). Is(ErrConflict) holds.
type ConflictError struct{ Current int }

func (e *ConflictError) Error() string {
	return fmt.Sprintf("translation: content version is now %d", e.Current)
}

func (e *ConflictError) Is(t error) bool { return t == ErrConflict }

// MaxSourceChars is the RULE-18 bound of one call (runes of the translatable text).
const MaxSourceChars = 100_000

// DefaultConcurrency is the number of provider calls in flight per request when Settings.MaxConcurrency is 0 (F24 8.5).
const DefaultConcurrency = 4

// error codes of translation.failed (F24 section 5).
const (
	CodeProviderError  = "provider_error"
	CodeQuota          = "quota"
	CodeCapPlan        = "cap_plan"
	CodeCapProvider    = "cap_provider"
	CodePrivacyBlocked = "privacy_blocked"
	CodeTimeout        = "timeout"
	CodeBadLanguage    = "bad_language"
)
