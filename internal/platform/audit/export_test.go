package audit

import (
	"bytes"
	"time"

	"github.com/google/uuid"
)

// Normalize and CanonJSON expose the unexported pieces the unit tests pin.
var (
	Normalize = normalize
	CanonJSON = canonicalOf
	AnchorKey = anchorKey
)

// SecretKeyParts and MaxDepth let the parity tests compare the Go lists with the migration.
var (
	SecretKeyParts = secretKeyParts
	SecretKey      = secretKey
	FoldKey        = foldKey
)

const (
	MaxDepth  = maxDepth
	FoldUpper = foldUpper
	FoldLower = foldLower
)

func canonicalOf(v any) (string, error) {
	var b bytes.Buffer
	err := canonJSON(&b, v, 0)
	return b.String(), err
}

// Sum is sha256 of one part.
func Sum(b []byte) []byte { return sum(b) }

// PayloadCanonical exposes payloadCanonical for the parity test against audit.payload_canonical.
func PayloadCanonical(ws, id uuid.UUID, created time.Time, actor, target, ip, agent *string, erased *time.Time, before, after []byte) ([]byte, error) {
	return payloadCanonical(ws, id, payloadRow{created: created, actor: actor, target: target, ip: ip, agent: agent, erased: erased, before: before, after: after})
}
