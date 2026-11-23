package secretstore

import (
	"context"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

// Reference schemes of portability.md 3.7 (closed list, see Schemes).
const (
	SchemeEnv      = "env"
	SchemeFile     = "file"
	SchemeSSM      = "ssm"
	SchemeGCPSM    = "gcpsm"
	SchemeOCIVault = "ocivault"
	SchemeVault    = "vault"
)

// MaxRefBytes bounds a reference.
const MaxRefBytes = 1024

// Schemes returns the closed scheme list in a stable order.
func Schemes() []string {
	return []string{SchemeEnv, SchemeFile, SchemeSSM, SchemeGCPSM, SchemeOCIVault, SchemeVault}
}

// KnownCaps is the closed capability list of this port: none are defined by portability.md 3.7 for secret stores.
func KnownCaps() []ports.Cap { return nil }

// Store reads one secret (portability.md 3.7). Errors are *ports.Error: KindNotFound, KindInvalid (bad or unknown-scheme reference),
// KindDenied, KindUnavailable. The error text never contains the value or the reference path.
type Store interface {
	ports.Adapter
	// Get returns the value of ref: "<scheme>://<path>" with a scheme from Schemes and a non-empty path. A store serves the schemes
	// it is configured for; another valid scheme is KindUnsupported. The result is a copy the caller zeroes.
	Get(ctx context.Context, ref string) ([]byte, error)
}

// Ref is a parsed reference.
type Ref struct{ Scheme, Path string }

// ParseRef splits and validates a reference: size <= MaxRefBytes, known scheme, non-empty path, no control character.
// The error never echoes the input.
func ParseRef(ref string) (Ref, error) {
	scheme, path, ok := strings.Cut(ref, "://")
	if !ok || path == "" || len(ref) > MaxRefBytes {
		return Ref{}, ports.Invalid("secretstore", "ParseRef", "expected <scheme>://<path>")
	}
	known := false
	for _, s := range Schemes() {
		known = known || s == scheme
	}
	if !known {
		return Ref{}, ports.Invalid("secretstore", "ParseRef", "unknown scheme")
	}
	for i := 0; i < len(path); i++ {
		if path[i] < 0x20 || path[i] == 0x7f {
			return Ref{}, ports.Invalid("secretstore", "ParseRef", "control character")
		}
	}
	return Ref{Scheme: scheme, Path: path}, nil
}
