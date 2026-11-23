package keybox

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/binary"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

// Fake is a deterministic, goroutine-safe Box. KEKs are the ids given to NewFake (derived from the id, so two Fakes with the same ids can
// unwrap each other's keys); any other id is KindNotFound. DEKs and nonces come from a counter, so a fixed call order gives fixed bytes.
// It reports no capabilities. It is a test double, not cryptographic custody: never use it outside tests.
type Fake struct {
	mu       sync.Mutex
	keks     map[string]cipher.AEAD
	n        uint64
	probeErr error
}

var _ Box = (*Fake)(nil)

// NewFake registers the KEK ids. Every id must pass ValidateKEKID.
func NewFake(kekIDs ...string) (*Fake, error) {
	f := &Fake{keks: map[string]cipher.AEAD{}}
	for _, id := range kekIDs {
		if err := ValidateKEKID(id); err != nil {
			return nil, err
		}
		k := sha256.Sum256([]byte("draqen-fake-kek|" + id))
		blk, _ := aes.NewCipher(k[:])
		f.keks[id], _ = cipher.NewGCM(blk)
	}
	return f, nil
}

func (*Fake) Provider() string { return "fake" }

func (*Fake) Caps() ports.Caps { return ports.NewCaps(nil, nil) }

func (f *Fake) Probe(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return ports.Sanitize("keybox", "Probe", f.probeErr)
}

// SetProbeError makes Probe return err (nil clears it).
func (f *Fake) SetProbeError(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.probeErr = err
}

// String and GoString keep key material out of logs.
func (*Fake) String() string   { return "keybox.Fake(redacted)" }
func (*Fake) GoString() string { return "keybox.Fake(redacted)" }

func (f *Fake) next() (uint64, []byte) {
	f.n++
	nonce := make([]byte, 12)
	binary.BigEndian.PutUint64(nonce[4:], f.n)
	return f.n, nonce
}

func (f *Fake) seal(kek cipher.AEAD, dek, aad []byte) []byte {
	_, nonce := f.next()
	return kek.Seal(nonce, nonce, dek, aad)
}

func open(kek cipher.AEAD, wrapped, aad []byte) ([]byte, error) {
	ns := kek.NonceSize()
	if len(wrapped) < ns+kek.Overhead() {
		return nil, &ports.Error{Kind: ports.KindIntegrity, Port: "keybox", Op: "Unwrap", Detail: "malformed wrapped key"}
	}
	dek, err := kek.Open(nil, wrapped[:ns], wrapped[ns:], aad)
	if err != nil || len(dek) != DEKBytes {
		return nil, &ports.Error{Kind: ports.KindIntegrity, Port: "keybox", Op: "Unwrap", Detail: "wrong AAD, KEK or bytes"}
	}
	return dek, nil
}

func (f *Fake) kek(id, op string) (cipher.AEAD, error) {
	if err := ValidateKEKID(id); err != nil {
		return nil, err
	}
	k, ok := f.keks[id]
	if !ok {
		return nil, ports.NotFound("keybox", op, "unknown KEK")
	}
	return k, nil
}
