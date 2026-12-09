package localfs

import (
	"context"
	"errors"
	"io/fs"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// Delete removes the object; an absent key is not an error. An object inside its retention date is KindConflict (best effort, see package doc).
func (s *Store) Delete(ctx context.Context, b objectstore.Bucket, key string) error {
	if err := s.check(ctx, "Delete", b, key); err != nil {
		return err
	}
	dir, name := relPath(b, key)
	defer s.lock(name)()
	if m, exists := s.current(b, key); exists && m.locked(s.clk.Now()) {
		return perr(ports.KindConflict, "Delete", "object locked")
	}
	if err := s.root.Remove(dir + "/" + name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return mapErr("Delete", err)
	}
	return nil
}
