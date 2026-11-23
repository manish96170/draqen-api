package keybox

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

// Capability flags of portability.md 3.7 (closed list, see KnownCaps).
const (
	CapHSM         ports.Cap = "hsm"
	CapAuditTrail  ports.Cap = "audit_trail"
	CapRotation    ports.Cap = "rotation"
	CapMultiRegion ports.Cap = "multi_region"
)

// KnownCaps is the closed capability list of this port.
func KnownCaps() []ports.Cap { return []ports.Cap{CapHSM, CapAuditTrail, CapRotation, CapMultiRegion} }

// DEKBytes is the length of a data key: AES-256.
const DEKBytes = 32

// MaxKEKIDBytes bounds a KEK identifier (an ARN, resource name, OCID, transit key name or file alias).
const MaxKEKIDBytes = 512

// Box wraps and unwraps data keys under a KEK (portability.md 3.7). Errors are *ports.Error: KindNotFound for an unknown KEK,
// KindIntegrity for wrong AAD or tampered or foreign wrapped bytes, KindInvalid for bad arguments, KindDenied, KindUnavailable.
//
// AAD (encryption context): F00-U48 and multi-company-deployment.md section 2 layer 6 require the data key to be generated and decrypted
// under the encryption context {workspace_id, purpose, v}, and decryption with another company's context must fail in the KMS itself.
// So GenerateDEK takes the aad the wrapped key is bound to (portability.md 3.7 listed GenerateDEK without it; the doc needs this
// amendment). aad is opaque bytes: the caller (tenantkms) encodes the context canonically (sorted keys, fixed encoding), and an adapter
// maps it to the provider's context (KMS EncryptionContext, Transit context). nil and empty are equal and mean "no context", allowed
// for non-tenant keys only. Unwrap and Rewrap require the AAD the key was bound to; Rewrap keeps that AAD.
type Box interface {
	ports.Adapter
	// GenerateDEK returns a fresh DEKBytes-long plain key and the same key wrapped under kekID and bound to aad. plain is never logged and the caller zeroes it.
	GenerateDEK(ctx context.Context, kekID string, aad []byte) (plain, wrapped []byte, err error)
	// Unwrap returns the plain DEK. The result is a fresh slice the caller zeroes.
	Unwrap(ctx context.Context, kekID string, wrapped []byte, aad []byte) ([]byte, error)
	// Rewrap moves a wrapped key from KEK from to KEK to without exposing the plain key to the caller (rotation by rewrap).
	Rewrap(ctx context.Context, from, to string, wrapped []byte, aad []byte) ([]byte, error)
}

// ValidateKEKID requires 1 to MaxKEKIDBytes bytes and no control character.
func ValidateKEKID(id string) error {
	if id == "" || len(id) > MaxKEKIDBytes {
		return ports.Invalid("keybox", "kekID", "empty or too long")
	}
	for i := 0; i < len(id); i++ {
		if id[i] < 0x20 || id[i] == 0x7f {
			return ports.Invalid("keybox", "kekID", "control character")
		}
	}
	return nil
}
