package providers

import (
	"context"
	"errors"
)

// Error classes adapters return (wrapped with %w is fine).
var (
	ErrUnsupported = errors.New("translation: unsupported")
	ErrQuota       = errors.New("translation: provider quota exceeded")
	ErrAuth        = errors.New("translation: provider authentication failed")
	ErrBadLang     = errors.New("translation: language pair not supported")
	ErrTransient   = errors.New("translation: transient provider failure")
	ErrTooLarge    = errors.New("translation: request too large")
)

// Errors the chain and the filter produce.
var (
	ErrPrivacyBlocked = errors.New("translation: blocked by privacy policy")
	ErrCircuitOpen    = errors.New("translation: circuit open")
	ErrUnavailable    = errors.New("translation: no provider could serve the request")
	ErrPartial        = errors.New("translation: some segments were not translated")
	ErrBadResponse    = errors.New("translation: provider response does not match the request")
)

// Class is the handling class of an error.
type Class int

const (
	ClassNone Class = iota
	ClassTransient
	ClassQuota
	ClassAuth
	ClassBadLang
	ClassUnsupported
	ClassTooLarge
	ClassCanceled
)

// Retryable reports whether the same provider may be tried again. Every class falls through to the next provider.
func (c Class) Retryable() bool { return c == ClassTransient }

// CountsForBreaker reports whether a failure of this class counts toward opening the circuit.
func (c Class) CountsForBreaker() bool { return c == ClassTransient }

// Classify maps err to a Class. nil is ClassNone; a caller cancel is ClassCanceled; an unknown error is transient.
func Classify(err error) Class {
	switch {
	case err == nil:
		return ClassNone
	case errors.Is(err, context.Canceled):
		return ClassCanceled
	case errors.Is(err, ErrAuth):
		return ClassAuth
	case errors.Is(err, ErrQuota):
		return ClassQuota
	case errors.Is(err, ErrBadLang):
		return ClassBadLang
	case errors.Is(err, ErrUnsupported):
		return ClassUnsupported
	case errors.Is(err, ErrTooLarge):
		return ClassTooLarge
	}
	return ClassTransient
}
