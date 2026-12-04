package safehttp

import (
	"errors"
	"fmt"
	"time"
)

// Problem codes of F20 RULE-5. Mapping them to API problems is a later unit.
const (
	CodeHostBlocked = "integration_host_blocked"
	CodeTLSFailed   = "integration_tls_failed"
)

var (
	ErrHostBlocked      = errors.New(CodeHostBlocked)
	ErrTLSFailed        = errors.New(CodeTLSFailed)
	ErrBreakerOpen      = errors.New("integration_circuit_open")
	ErrResponseTooLarge = errors.New("integration_response_too_large")
	ErrTooManyRedirects = errors.New("integration_too_many_redirects")
	ErrRetryAfter       = errors.New("integration_retry_after")
	ErrTransport        = errors.New("integration_transport_failed")
	ErrEncoding         = errors.New("integration_unsupported_encoding")
)

// RetryAfterError reports that the remote asked us to wait; no request was sent.
type RetryAfterError struct{ Until time.Time }

func (e *RetryAfterError) Error() string {
	return fmt.Sprintf("%s: until %s", ErrRetryAfter, e.Until.UTC().Format(time.RFC3339))
}

func (e *RetryAfterError) Is(target error) bool { return target == ErrRetryAfter }

// Code returns the F20 problem code carried by err, or "" when it carries none.
func Code(err error) string {
	switch {
	case errors.Is(err, ErrHostBlocked):
		return CodeHostBlocked
	case errors.Is(err, ErrTLSFailed):
		return CodeTLSFailed
	}
	return ""
}

func blocked(reason string) error { return fmt.Errorf("%w: %s", ErrHostBlocked, reason) }

// transport returns a sanitised failure: a fixed reason, never the peer address, resolver text or URL.
func transport(reason string) error { return fmt.Errorf("%w: %s", ErrTransport, reason) }
