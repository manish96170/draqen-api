package cursorkey

import (
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
)

// MinRootKey is the shortest accepted root key in bytes.
const MinRootKey = 32

// KeyIDSize is the size of a key id in bytes.
const KeyIDSize = 8

const (
	infoPurpose = "draqen/cursor/purpose/"
	infoID      = "draqen/cursor/id"
	maxPurp     = 64
)

var (
	// ErrShortKey: a root key is shorter than MinRootKey.
	ErrShortKey = errors.New("cursorkey: root key too short")
	// ErrPurpose: the purpose is empty, too long or has a character outside [a-z0-9._-].
	ErrPurpose = errors.New("cursorkey: invalid purpose")
	// ErrNoKey: the ring is empty or has no key with the id in the cursor.
	ErrNoKey = errors.New("cursorkey: unknown key id")
	// ErrDuplicateKey: two root keys of a ring have the same id.
	ErrDuplicateKey = errors.New("cursorkey: duplicate root key")
)

// KeyID names a root key without revealing it: the first bytes of an HKDF output labelled for ids, which is not a purpose key.
type KeyID [KeyIDSize]byte

func (k KeyID) String() string { return hex.EncodeToString(k[:]) }

type root struct {
	id  KeyID
	key []byte
}

// Ring is the current root key and the previous ones that still verify. It is immutable after New and safe for concurrent use.
type Ring struct {
	cur  root
	prev []root
}

// New builds a ring; current signs, previous only verify (rotation window). Every key is copied. Errors never contain key bytes.
func New(current []byte, previous ...[]byte) (*Ring, error) {
	c, err := newRoot(current)
	if err != nil {
		return nil, err
	}
	r := &Ring{cur: c}
	seen := map[KeyID]bool{c.id: true}
	for _, p := range previous {
		pr, err := newRoot(p)
		if err != nil {
			return nil, err
		}
		if seen[pr.id] {
			return nil, ErrDuplicateKey
		}
		seen[pr.id] = true
		r.prev = append(r.prev, pr)
	}
	return r, nil
}

func newRoot(key []byte) (root, error) {
	if len(key) < MinRootKey {
		return root{}, ErrShortKey
	}
	b, err := hkdf.Key(sha256.New, key, nil, infoID, KeyIDSize)
	if err != nil {
		return root{}, fmt.Errorf("cursorkey: derive key id: %w", err)
	}
	r := root{key: append([]byte(nil), key...)}
	copy(r.id[:], b)
	return r, nil
}

// CurrentID is the id of the key that signs.
func (r *Ring) CurrentID() KeyID { return r.cur.id }

func (r *Ring) find(id KeyID) (root, bool) {
	if id == r.cur.id {
		return r.cur, true
	}
	for _, p := range r.prev {
		if p.id == id {
			return p, true
		}
	}
	return root{}, false
}

// String and GoString keep keys out of logs and %v.
func (*Ring) String() string   { return "cursorkey.Ring(redacted)" }
func (*Ring) GoString() string { return "cursorkey.Ring(redacted)" }

func validPurpose(p string) bool {
	if p == "" || len(p) > maxPurp {
		return false
	}
	for _, c := range p {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func derive(rt root, purpose string) ([]byte, error) {
	if !validPurpose(purpose) {
		return nil, ErrPurpose
	}
	return hkdf.Key(sha256.New, rt.key, nil, infoPurpose+purpose, sha256.Size)
}

// DeriveKey returns the 32-byte key of purpose for the current root key: stable for the life of the root key, different for each purpose.
// The caller must not log it. Use Seal and Open for cursors so the key id travels with the cursor.
func (r *Ring) DeriveKey(purpose string) ([]byte, error) { return derive(r.cur, purpose) }

// DeriveKeyFor returns the key of purpose for the root key named by id (the current or a previous one), for code that verifies with its own
// encoding. Prefer Seal and Open.
func (r *Ring) DeriveKeyFor(id KeyID, purpose string) ([]byte, error) {
	rt, ok := r.find(id)
	if !ok {
		return nil, ErrNoKey
	}
	return derive(rt, purpose)
}
