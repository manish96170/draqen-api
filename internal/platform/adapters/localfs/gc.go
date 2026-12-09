package localfs

import (
	"context"
	"io/fs"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// readDir lists one directory below the root.
func (s *Store) readDir(p string) ([]fs.DirEntry, error) {
	d, err := s.root.Open(p)
	if err != nil {
		return nil, mapErr("List", err)
	}
	defer func() { _ = d.Close() }()
	es, err := d.ReadDir(-1)
	return es, mapErr("List", err)
}

// Sweep removes temporary files left by a crashed Put that are older than olderThan (at least a minute, so a running Put is never hit)
// and returns how many it removed. Leftover files are never visible to Get, Head or List; Sweep only frees the space.
func (s *Store) Sweep(ctx context.Context, olderThan time.Duration) (int, error) {
	if olderThan < time.Minute {
		return 0, ports.Invalid("objectstore", "Sweep", "olderThan must be at least one minute")
	}
	cutoff, n := s.clk.Now().Add(-olderThan), 0
	for _, bk := range objectstore.Buckets() {
		b := string(bk)
		subs, err := s.readDir(b)
		if err != nil {
			return n, err
		}
		for _, d := range subs {
			if err := ctxErr(ctx, "Sweep"); err != nil {
				return n, err
			}
			if d.IsDir() {
				n += s.sweepDir(b+"/"+d.Name(), cutoff)
			}
		}
	}
	return n, nil
}

func (s *Store) sweepDir(dir string, cutoff time.Time) int {
	files, err := s.readDir(dir)
	n := 0
	for _, e := range files {
		if err != nil || !strings.HasPrefix(e.Name(), tmpPrefix) || !e.Type().IsRegular() {
			continue
		}
		if info, ierr := e.Info(); ierr == nil && info.ModTime().Before(cutoff) && s.root.Remove(dir+"/"+e.Name()) == nil {
			n++
		}
	}
	return n
}
