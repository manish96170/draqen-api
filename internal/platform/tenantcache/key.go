package tenantcache

import "errors"

// ErrErrorKey is returned by Guard for a key that came from Key with a nil workspace or an empty kind.
var ErrErrorKey = errors.New("tenantcache: error key refused")

// Guard is the cache-boundary check of the U73 contract: a cache calls it on every read and write and refuses the key on error.
// It is the only code of this file; the key itself is built only by Key or MustKey in api.go. UNAPPROVED EXTRA (owner question).
func Guard(key string) error {
	if IsErrorKey(key) {
		return ErrErrorKey
	}
	return nil
}
