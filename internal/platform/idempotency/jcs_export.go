package idempotency

// CanonicalJSON returns the RFC 8785 form of one JSON value; false when the value has no exact canonical form (trailing data, duplicate member
// names, a number outside float64 that is not an integer literal). The configuration engine hashes its snapshots with it (F00-U21).
func CanonicalJSON(b []byte) ([]byte, bool) { return canonicalJSON(b) }
