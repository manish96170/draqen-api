package releases

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"

	"github.com/google/uuid"
)

// UnitEventsForTest is the events adapter of the module, for the dbtest that runs the service on the real events unit.
func UnitEventsForTest() Events { return unitEvents{} }

func BindingForTest(ws uuid.UUID, list string, parts ...string) []byte {
	return binding(ws, list, parts...)
}

func EncodeCursorForTest(key []byte, k string, id uuid.UUID, bind []byte) string {
	return encodeCursor(key, k, id, bind)
}

// DecodeCursorForTest returns the sort key of the token, "" for the empty token.
func DecodeCursorForTest(key []byte, tok string, bind []byte) (string, error) {
	c, err := decodeCursor(key, tok, bind)
	if c == nil {
		return "", err
	}
	return c.K, err
}

// ForgedCursorForTest swaps the payload of tok for one naming key and id and keeps the old seal.
func ForgedCursorForTest(tok, key string, id uuid.UUID) string {
	b, _ := base64.RawURLEncoding.DecodeString(tok)
	p, _ := json.Marshal(cursor{K: key, I: id})
	return base64.RawURLEncoding.EncodeToString(append(p, b[len(b)-sha256.Size:]...))
}

// WithStoreForTest returns m with a test store built from the cursor key Register resolved (explicit or derived).
func WithStoreForTest(m Module, f func(key []byte) Store) Module { m.storeFor = f; return m }
