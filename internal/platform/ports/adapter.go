package ports

import (
	"context"
	"time"
)

// ProbeTimeout is the longest an Adapter.Probe may block (portability.md 3.2).
const ProbeTimeout = 2 * time.Second

// Adapter is embedded by every port (portability.md 3.2).
type Adapter interface {
	// Provider names the implementation: "aws", "gcp", "oci", "minio", "localfs", "postgres", "smtp", "fake". Lower-case [a-z0-9-]+.
	// For logs, metrics and /v1/ready only: callers branch on Caps, never on this value.
	Provider() string
	// Caps reports the capabilities. The result is a copy the caller may modify.
	Caps() Caps
	// Probe checks reachability and credentials for /v1/ready and `dq doctor`. It must return within ProbeTimeout. A failure is an
	// *Error (KindUnavailable, KindDenied or KindTimeout) whose text never contains a credential.
	Probe(ctx context.Context) error
}

// ProbeWithin runs a.Probe with ProbeTimeout enforced by the caller, so a misbehaving adapter cannot stall readiness: it returns
// KindTimeout at the deadline even if Probe ignores its context. A nil adapter is KindInvalid.
func ProbeWithin(ctx context.Context, a Adapter) error {
	if a == nil {
		return Invalid("ports", "ProbeWithin", "nil adapter")
	}
	ctx, cancel := context.WithTimeout(ctx, ProbeTimeout)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- a.Probe(ctx) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return &Error{Kind: KindTimeout, Port: "ports", Op: "Probe", Detail: a.Provider(), Cause: ctx.Err()}
	}
}

// ValidProvider reports whether name is a legal Provider() value.
func ValidProvider(name string) bool {
	if name == "" || len(name) > 32 {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}
