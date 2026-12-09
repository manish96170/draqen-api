package localkey

import (
	"context"
	"crypto/rand"
	"encoding/binary"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/keybox"
)

const (
	wrapVersion = 1
	headerBytes = 1 + 4
)

func integrity(op, detail string) error { return perr(ports.KindIntegrity, op, detail) }

// dekAAD binds a wrapped DEK to its KEK file (id hash and version) and to the caller's context. nil and empty contexts are equal.
func dekAAD(kekFile string, aad []byte) []byte {
	return append([]byte("draqen-localkey-dek-v1\x00"+kekFile+"\x00"), aad...)
}

// kek returns the plain KEK of id at version (0 selects the newest). The caller wipes it. An unknown id is KindNotFound; a missing version
// of a known id is KindIntegrity (a wrapped key naming it is foreign or damaged).
func (b *Box) kek(op, id string, version uint32) (kek []byte, used uint32, err error) {
	if err := keybox.ValidateKEKID(id); err != nil {
		return nil, 0, err
	}
	latest, err := b.latest(id)
	if err != nil {
		return nil, 0, err
	}
	if latest == 0 {
		return nil, 0, ports.NotFound("keybox", op, "unknown KEK")
	}
	if version == 0 {
		version = latest
	}
	if version > latest {
		return nil, 0, integrity(op, "unknown KEK version")
	}
	kek, err = b.readKEKFile(fileName(id, version))
	return kek, version, err
}

func (b *Box) seal(kek []byte, file string, version uint32, dek, aad []byte) ([]byte, error) {
	k, err := newGCM(kek)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, nonceBytes)
	if _, err := rand.Read(nonce); err != nil {
		return nil, perr(ports.KindUnavailable, "Wrap", "no randomness")
	}
	out := binary.BigEndian.AppendUint32([]byte{wrapVersion}, version)
	out = append(out, nonce...)
	return k.Seal(out, nonce, dek, dekAAD(file, aad)), nil
}

func (b *Box) open(op, id string, wrapped, aad []byte) ([]byte, error) {
	if len(wrapped) < headerBytes+nonceBytes+keybox.DEKBytes+16 || wrapped[0] != wrapVersion {
		return nil, integrity(op, "malformed wrapped key")
	}
	version := binary.BigEndian.Uint32(wrapped[1:headerBytes])
	if version == 0 {
		return nil, integrity(op, "malformed wrapped key")
	}
	kek, _, err := b.kek(op, id, version)
	defer clear(kek)
	if err != nil {
		return nil, err
	}
	k, err := newGCM(kek)
	if err != nil {
		return nil, err
	}
	body := wrapped[headerBytes:]
	dek, err := k.Open(nil, body[:nonceBytes], body[nonceBytes:], dekAAD(fileName(id, version), aad))
	if err != nil || len(dek) != keybox.DEKBytes {
		clear(dek)
		return nil, integrity(op, "wrong AAD, KEK or bytes")
	}
	return dek, nil
}

// GenerateDEK returns a fresh random DEK and the same key wrapped under the newest version of kekID.
func (b *Box) GenerateDEK(ctx context.Context, kekID string, aad []byte) (plain, wrapped []byte, err error) {
	if err := ctxErr(ctx, "GenerateDEK"); err != nil {
		return nil, nil, err
	}
	kek, version, err := b.kek("GenerateDEK", kekID, 0)
	defer clear(kek)
	if err != nil {
		return nil, nil, err
	}
	plain = make([]byte, keybox.DEKBytes)
	if _, err := rand.Read(plain); err != nil {
		return nil, nil, perr(ports.KindUnavailable, "GenerateDEK", "no randomness")
	}
	wrapped, err = b.seal(kek, fileName(kekID, version), version, plain, aad)
	if err != nil {
		clear(plain)
		return nil, nil, err
	}
	return plain, wrapped, nil
}

// Unwrap returns the plain DEK; the caller wipes it.
func (b *Box) Unwrap(ctx context.Context, kekID string, wrapped, aad []byte) ([]byte, error) {
	if err := ctxErr(ctx, "Unwrap"); err != nil {
		return nil, err
	}
	return b.open("Unwrap", kekID, wrapped, aad)
}

// Rewrap moves a wrapped key to the newest version of KEK to (which may be the same id: rotation by rewrap). The plain DEK stays inside.
func (b *Box) Rewrap(ctx context.Context, from, to string, wrapped, aad []byte) ([]byte, error) {
	if err := ctxErr(ctx, "Rewrap"); err != nil {
		return nil, err
	}
	dek, err := b.open("Rewrap", from, wrapped, aad)
	defer clear(dek)
	if err != nil {
		return nil, err
	}
	kek, version, err := b.kek("Rewrap", to, 0)
	defer clear(kek)
	if err != nil {
		return nil, err
	}
	return b.seal(kek, fileName(to, version), version, dek, aad)
}
