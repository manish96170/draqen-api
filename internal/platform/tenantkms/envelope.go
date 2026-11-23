package tenantkms

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// MaxPlaintextBytes bounds one Seal. UNAPPROVED EXTRA (no spec text, owner question).
const MaxPlaintextBytes = 4 << 20

func integrity(op string) error {
	return &ports.Error{Kind: ports.KindIntegrity, Port: "tenantkms", Op: op, Detail: "context or bytes mismatch"}
}

// dek returns a copy of the plain data key of gen. The caller zeroes it.
func (s *Service) dek(ctx context.Context, p tenancy.Placement, gen int) ([]byte, error) {
	if s.isShredded(p) {
		return nil, ErrShredded
	}
	ck := cacheKey(p.WorkspaceID, gen, p.Epoch)
	if k, ok, err := s.cache.get(ck, s.cfg.Clock.Now()); err != nil || ok {
		return k, err
	}
	rec, err := s.mutate(ctx, p, false, nil)
	if err != nil {
		return nil, err
	}
	w, ok := rec.Wrapped[gen]
	if !ok {
		return nil, ErrUnknownGen
	}
	aad, err := Context{WorkspaceID: p.WorkspaceID, Purpose: ReservedPurpose, Gen: gen}.Encode()
	if err != nil {
		return nil, err
	}
	k, err := s.cfg.Box.Unwrap(ctx, rec.KEK, w, aad)
	if err != nil {
		return nil, ports.Sanitize("tenantkms", "Unwrap", err)
	}
	now := s.cfg.Clock.Now()
	if err := s.cache.put(ck, p.WorkspaceID, k, now.Add(s.cfg.TTL), now); err != nil {
		clear(k)
		return nil, err
	}
	return k, nil
}

// DataKey returns the plain data key of the generation. The caller zeroes Bytes; Key never prints its bytes.
func (s *Service) DataKey(ctx context.Context, p tenancy.Placement, gen int) (Key, error) {
	k, err := s.dek(ctx, p, gen)
	if err != nil {
		return Key{}, err
	}
	return Key{Gen: gen, Bytes: k}, nil
}

func gcm(key []byte) (cipher.AEAD, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, ports.Invalid("tenantkms", "cipher", "key length")
	}
	return cipher.NewGCM(b)
}

// Seal encrypts plaintext with AES-256-GCM under the current data key. The additional data is the canonical Context bytes, Data is
// nonce followed by ciphertext.
func (s *Service) Seal(ctx context.Context, p tenancy.Placement, purpose string, plaintext []byte) (Sealed, error) {
	if err := validContentPurpose(purpose); err != nil {
		return Sealed{}, err
	}
	if len(plaintext) > MaxPlaintextBytes {
		return Sealed{}, ports.Invalid("tenantkms", "Seal", "plaintext too large")
	}
	if s.isShredded(p) {
		return Sealed{}, ErrShredded
	}
	rec, err := s.mutate(ctx, p, true, nil)
	if err != nil {
		return Sealed{}, err
	}
	gen := rec.Current
	aad, err := Context{WorkspaceID: p.WorkspaceID, Purpose: purpose, Gen: gen}.Encode()
	if err != nil {
		return Sealed{}, err
	}
	k, err := s.dek(ctx, p, gen)
	if err != nil {
		return Sealed{}, err
	}
	defer clear(k)
	a, err := gcm(k)
	if err != nil {
		return Sealed{}, err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return Sealed{}, ports.Sanitize("tenantkms", "Seal", err)
	}
	return Sealed{WorkspaceID: p.WorkspaceID, Purpose: purpose, Gen: gen, Data: a.Seal(nonce, nonce, plaintext, aad)}, nil
}

// Open decrypts s. It refuses another company, another purpose and a tampered generation or ciphertext with a KindIntegrity error.
func (s *Service) Open(ctx context.Context, p tenancy.Placement, purpose string, sl Sealed) ([]byte, error) {
	if err := validContentPurpose(purpose); err != nil {
		return nil, err
	}
	if s.isShredded(p) {
		return nil, ErrShredded
	}
	if sl.WorkspaceID != p.WorkspaceID || sl.Purpose != purpose {
		return nil, integrity("Open")
	}
	aad, err := Context{WorkspaceID: p.WorkspaceID, Purpose: purpose, Gen: sl.Gen}.Encode()
	if err != nil {
		return nil, integrity("Open")
	}
	k, err := s.dek(ctx, p, sl.Gen)
	if err != nil {
		return nil, err
	}
	defer clear(k)
	a, err := gcm(k)
	if err != nil {
		return nil, err
	}
	n := a.NonceSize()
	if len(sl.Data) < n+a.Overhead() {
		return nil, integrity("Open")
	}
	pt, err := a.Open(nil, sl.Data[:n], sl.Data[n:], aad)
	if err != nil {
		return nil, integrity("Open")
	}
	return pt, nil
}
