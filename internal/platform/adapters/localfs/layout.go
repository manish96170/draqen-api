package localfs

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"regexp"

	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

const tmpPrefix = ".tmp-"

var objName = regexp.MustCompile(`^[0-9a-f]{64}$`)

// relPath maps a validated bucket and key to the directory and file name below the root. The name is the hash of the key bytes.
func relPath(b objectstore.Bucket, key string) (dir, name string) {
	sum := sha256.Sum256([]byte(key))
	name = hex.EncodeToString(sum[:])
	return string(b) + "/" + name[:2], name
}

func randHex() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// check validates the context, bucket and key of one object call.
func (s *Store) check(ctx context.Context, op string, b objectstore.Bucket, key string) error {
	if err := ctxErr(ctx, op); err != nil {
		return err
	}
	if err := objectstore.ValidateBucket(b); err != nil {
		return err
	}
	return objectstore.ValidateKey(key)
}

// lock serialises writers of one name inside this process (check of the old object and the replacement are one step).
func (s *Store) lock(name string) func() {
	m := &s.locks[(int(name[0])*31+int(name[1]))%len(s.locks)]
	m.Lock()
	return m.Unlock
}
