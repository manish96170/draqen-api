package tenantkms

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

// MaxPurposeBytes bounds a purpose. ReservedPurpose is the context purpose of wrapped data keys; callers may not use it for content.
// Both are UNAPPROVED EXTRAS (no spec text, owner question).
const (
	MaxPurposeBytes = 64
	ReservedPurpose = "data-key"
)

// Context is an UNAPPROVED EXTRA type (owner question): the encryption context {workspace_id, purpose, v} of multi-company-deployment.md section 2 layer 6.
type Context struct {
	WorkspaceID uuid.UUID
	Purpose     string
	Gen         int
}

// wire fixes the field order (alphabetical, the canonical order) and the types, so equal contexts give equal bytes.
type wire struct {
	Purpose     string `json:"purpose"`
	V           int    `json:"v"`
	WorkspaceID string `json:"workspace_id"`
}

// Encode returns the canonical bytes: JSON with sorted keys and no spaces, for example {"purpose":"p","v":1,"workspace_id":"<uuid>"}.
// The same encoding gives the aad of keybox.Box (purpose ReservedPurpose) and of the content cipher (the caller purpose). An invalid context is an error, never empty aad.
func (c Context) Encode() ([]byte, error) {
	if err := validateContext(c); err != nil {
		return nil, err
	}
	return json.Marshal(wire{Purpose: c.Purpose, V: c.Gen, WorkspaceID: c.WorkspaceID.String()})
}

func validateContext(c Context) error {
	if c.WorkspaceID == uuid.Nil {
		return ports.Invalid("tenantkms", "Context", "workspace id")
	}
	if c.Gen < 1 {
		return ports.Invalid("tenantkms", "Context", "generation")
	}
	return validPurposeText(c.Purpose)
}

func validPurposeText(p string) error {
	if p == "" || len(p) > MaxPurposeBytes {
		return ports.Invalid("tenantkms", "Context", "purpose length")
	}
	for i := 0; i < len(p); i++ {
		b := p[i]
		ok := b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_' || b == '-' || b == '.'
		if !ok {
			return ports.Invalid("tenantkms", "Context", "purpose character")
		}
	}
	return nil
}

// validContentPurpose is validPurposeText without the reserved key-wrap purpose.
func validContentPurpose(p string) error {
	if p == ReservedPurpose {
		return ports.Invalid("tenantkms", "Context", "reserved purpose")
	}
	return validPurposeText(p)
}

// String, GoString and Format keep the plain key out of logs and error text.
func (Key) String() string   { return "tenantkms.Key(redacted)" }
func (Key) GoString() string { return "tenantkms.Key(redacted)" }

// Format redacts every verb, including %x and %v on a pointer.
func (Key) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte("tenantkms.Key(redacted)")) }

func genText(g int) string { return strconv.Itoa(g) }
