// Package versioning holds the expected_version helper for PATCH of versioned aggregates (F00 2.2 idempotency section, 12-api-conventions).
//
// Owner feature: F00. Implemented by U17.
package versioning

import "github.com/manish96170/draqen-api/internal/platform/apperr"

// Check compares the stored version cur with the client's expected_version. An absent expected (nil) means the client did not ask for a
// check and returns nil. A mismatch returns apperr.Conflict(current), a 409 whose extensions.current is the object as stored now; pass nil
// for current when the caller may not read the object (the generic conflict, D-07).
func Check(cur int, expected *int, current any) error {
	if expected == nil || *expected == cur {
		return nil
	}
	return apperr.Conflict(current)
}
