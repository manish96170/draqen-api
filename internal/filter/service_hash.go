package filter

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Canonical is the canonical JSON of a document: object keys sorted, no insignificant whitespace, no HTML escaping, numbers as the
// shortest float64 text. Pass a normalized AST for a stable form. A value that cannot be encoded yields nil.
func Canonical(ast AST) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(ast); err != nil {
		return nil
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// Hash is the filter_hash (F07 4.7): hex sha256 of Canonical. Callers hash the output of Normalize so equal intents hash equal.
func Hash(ast AST) string {
	sum := sha256.Sum256(Canonical(ast))
	return hex.EncodeToString(sum[:])
}
