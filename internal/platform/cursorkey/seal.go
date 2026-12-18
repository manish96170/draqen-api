package cursorkey

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
)

const version byte = 1

// ErrBadToken: the token is malformed, signed for another purpose, binding or key, or edited.
var ErrBadToken = errors.New("cursorkey: invalid token")

func mac(key []byte, id KeyID, bind, payload []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte{version})
	h.Write(id[:])
	n := binary.BigEndian.AppendUint64(nil, uint64(len(bind)))
	h.Write(n)
	h.Write(bind)
	h.Write(payload)
	return h.Sum(nil)
}

// Seal returns base64url(version | key id | payload | HMAC-SHA256) signed with the purpose key of the current root key. bind is what the
// cursor is valid for (workspace, list, query); it is not stored, the caller supplies it again to Open.
func (r *Ring) Seal(purpose string, bind, payload []byte) (string, error) {
	k, err := derive(r.cur, purpose)
	if err != nil {
		return "", err
	}
	b := make([]byte, 0, 1+KeyIDSize+len(payload)+sha256.Size)
	b = append(b, version)
	b = append(b, r.cur.id[:]...)
	b = append(b, payload...)
	b = append(b, mac(k, r.cur.id, bind, payload)...)
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Open verifies token for purpose and bind against the key named in it (the current or a previous root key) and returns the payload.
func (r *Ring) Open(purpose string, bind []byte, token string) ([]byte, error) {
	if !validPurpose(purpose) {
		return nil, ErrPurpose
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(b) < 1+KeyIDSize+sha256.Size || b[0] != version {
		return nil, ErrBadToken
	}
	var id KeyID
	copy(id[:], b[1:1+KeyIDSize])
	rt, ok := r.find(id)
	if !ok {
		return nil, ErrNoKey
	}
	k, err := derive(rt, purpose)
	if err != nil {
		return nil, err
	}
	payload, sum := b[1+KeyIDSize:len(b)-sha256.Size], b[len(b)-sha256.Size:]
	if !hmac.Equal(sum, mac(k, id, bind, payload)) {
		return nil, ErrBadToken
	}
	return append([]byte(nil), payload...), nil
}
