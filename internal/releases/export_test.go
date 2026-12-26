package releases

import (
	"github.com/google/uuid"
)

// UnitEventsForTest is the events adapter of the module, for the dbtest that runs the service on the real events unit.
func UnitEventsForTest() Events { return unitEvents{} }

func BindingForTest(ws uuid.UUID, list string, parts ...string) []byte {
	return binding(ws, list, parts...)
}

func EncodeCursorForTest(s Sealer, list, k string, id uuid.UUID, bind []byte) (string, error) {
	return encodeCursor(s, list, k, id, bind)
}

// DecodeCursorForTest returns the sort key of the token, "" for the empty token.
func DecodeCursorForTest(s Sealer, list, tok string, bind []byte) (string, error) {
	c, err := decodeCursor(s, list, tok, bind)
	if c == nil {
		return "", err
	}
	return c.K, err
}

// WithStoreForTest returns m with a test store built from the ring Register resolved (nil without the server key).
func WithStoreForTest(m Module, f func(r Sealer) Store) Module { m.storeFor = f; return m }
