package billing

import "errors"

var (
	// ErrUnknownProvider is returned when a provider name is empty or not registered; selection fails closed.
	ErrUnknownProvider = errors.New("billing: unknown provider")
	// ErrUnsupported is returned by an operation the provider does not offer (see Capabilities).
	ErrUnsupported = errors.New("billing: operation not supported by provider")
	// ErrInvalidInput is returned for a malformed call before any provider traffic.
	ErrInvalidInput = errors.New("billing: invalid input")
	// ErrNotFound is returned when the provider has no such reference.
	ErrNotFound = errors.New("billing: reference not found")
	// ErrProviderFailed wraps a provider outage or rejection (wire code billing_provider_error, 502, retryable).
	ErrProviderFailed = errors.New("billing: provider call failed")
)
