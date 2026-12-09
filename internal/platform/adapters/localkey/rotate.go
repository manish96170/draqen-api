package localkey

import (
	"context"
	"crypto/rand"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/keybox"
)

// CreateKEK creates version 1 of a KEK with fresh random key material. An existing id is KindConflict.
func (b *Box) CreateKEK(ctx context.Context, id string) (uint32, error) {
	return b.add(ctx, "CreateKEK", id, false)
}

// Rotate adds a new newest version of an existing KEK. Older versions stay, so wrapped keys keep opening until they are rewrapped
// (Rewrap from the id to itself moves them to the new version). An unknown id is KindNotFound.
func (b *Box) Rotate(ctx context.Context, id string) (uint32, error) {
	return b.add(ctx, "Rotate", id, true)
}

func (b *Box) add(ctx context.Context, op, id string, existing bool) (uint32, error) {
	if err := ctxErr(ctx, op); err != nil {
		return 0, err
	}
	if err := keybox.ValidateKEKID(id); err != nil {
		return 0, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	latest, err := b.latest(id)
	if err != nil {
		return 0, err
	}
	if existing && latest == 0 {
		return 0, ports.NotFound("keybox", op, "unknown KEK")
	}
	if !existing && latest != 0 {
		return 0, perr(ports.KindConflict, op, "KEK exists")
	}
	kek := make([]byte, keybox.DEKBytes)
	defer clear(kek)
	if _, err := rand.Read(kek); err != nil {
		return 0, perr(ports.KindUnavailable, op, "no randomness")
	}
	return latest + 1, b.writeKEK(id, latest+1, kek)
}
