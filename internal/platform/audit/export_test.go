package audit

import "bytes"

// Normalize and CanonJSON expose the unexported pieces the unit tests pin.
var (
	Normalize = normalize
	CanonJSON = canonicalOf
	AnchorKey = anchorKey
)

func canonicalOf(v any) (string, error) {
	var b bytes.Buffer
	err := canonJSON(&b, v, 0)
	return b.String(), err
}

// Sum is sha256 of one part.
func Sum(b []byte) []byte { return sum(b) }
