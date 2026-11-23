package keybox

import (
	"context"
	"crypto/sha256"
	"encoding/binary"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func ctxErr(ctx context.Context, op string) error {
	if err := ctx.Err(); err != nil {
		return &ports.Error{Kind: ports.KindTimeout, Port: "keybox", Op: op, Cause: err}
	}
	return nil
}

func (f *Fake) GenerateDEK(ctx context.Context, kekID string, aad []byte) (plain, wrapped []byte, err error) {
	if err := ctxErr(ctx, "GenerateDEK"); err != nil {
		return nil, nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	kek, err := f.kek(kekID, "GenerateDEK")
	if err != nil {
		return nil, nil, err
	}
	seed := make([]byte, 8)
	binary.BigEndian.PutUint64(seed, f.n)
	sum := sha256.Sum256(append([]byte("draqen-fake-dek|"+kekID+"|"), seed...))
	return append([]byte(nil), sum[:]...), f.seal(kek, sum[:], aad), nil
}

func (f *Fake) Unwrap(ctx context.Context, kekID string, wrapped, aad []byte) ([]byte, error) {
	if err := ctxErr(ctx, "Unwrap"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	kek, err := f.kek(kekID, "Unwrap")
	if err != nil {
		return nil, err
	}
	return open(kek, wrapped, aad)
}

func (f *Fake) Rewrap(ctx context.Context, from, to string, wrapped, aad []byte) ([]byte, error) {
	if err := ctxErr(ctx, "Rewrap"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	src, err := f.kek(from, "Rewrap")
	if err != nil {
		return nil, err
	}
	dst, err := f.kek(to, "Rewrap")
	if err != nil {
		return nil, err
	}
	dek, err := open(src, wrapped, aad)
	if err != nil {
		return nil, err
	}
	defer func() { clear(dek) }()
	return f.seal(dst, dek, aad), nil
}
