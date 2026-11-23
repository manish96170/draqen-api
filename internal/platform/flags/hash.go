package flags

import (
	"crypto/sha256"
	"encoding/binary"

	"github.com/google/uuid"
)

// Bucket is the stable rollout bucket 0..99 of a (flag key, subject): the first 8 bytes of sha256(key, 0x00, subject uuid bytes) as a
// big-endian integer, modulo 100. A flag is on for a subject when Bucket < rollout_percent, so raising the percentage only adds
// subjects. Changing this function moves every rollout (golden vectors in hash_test.go). UNAPPROVED export: the spec fixes only
// "stable hash(key, workspace_id or user_id) mod 100 < rollout_percent" (F00 RULE-30).
func Bucket(key string, subject uuid.UUID) int {
	h := sha256.New()
	h.Write([]byte(key))
	h.Write([]byte{0})
	h.Write(subject[:])
	return int(binary.BigEndian.Uint64(h.Sum(nil)[:8]) % 100)
}
