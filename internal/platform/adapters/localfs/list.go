package localfs

import (
	"context"
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// List reads the trailers of the bucket (see package doc for the cost). Temporary files, damaged files and anything that is not a
// regular object file are skipped.
func (s *Store) List(ctx context.Context, b objectstore.Bucket, prefix, after string, limit int) ([]objectstore.Info, string, error) {
	if err := ctxErr(ctx, "List"); err != nil {
		return nil, "", err
	}
	if err := objectstore.ValidateBucket(b); err != nil {
		return nil, "", err
	}
	if limit < 1 || limit > objectstore.MaxListLimit {
		return nil, "", ports.Invalid("objectstore", "List", "limit out of range")
	}
	dirs, err := s.readDir(string(b))
	if err != nil {
		return nil, "", err
	}
	var all []objectstore.Info
	for _, d := range dirs {
		if err := ctxErr(ctx, "List"); err != nil {
			return nil, "", err
		}
		if d.IsDir() && len(d.Name()) == 2 {
			all = append(all, s.scanDir(b, string(b)+"/"+d.Name(), prefix, after)...)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Key < all[j].Key })
	if len(all) <= limit {
		return all, "", nil
	}
	return all[:limit], all[limit-1].Key, nil
}

func (s *Store) scanDir(b objectstore.Bucket, dir, prefix, after string) []objectstore.Info {
	files, err := s.readDir(dir)
	if err != nil {
		return nil
	}
	var out []objectstore.Info
	for _, e := range files {
		if !e.Type().IsRegular() || !objName.MatchString(e.Name()) {
			continue
		}
		f, m, err := s.openRel("List", dir+"/"+e.Name())
		if err != nil {
			continue
		}
		_ = f.Close()
		if _, name := relPath(b, m.Key); name == e.Name() && strings.HasPrefix(m.Key, prefix) && m.Key > after {
			out = append(out, m.info(b))
		}
	}
	return out
}
