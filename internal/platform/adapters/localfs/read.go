package localfs

import (
	"context"
	"io"
	"os"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

const chunk = 64 << 10

// openRel opens one object file below the root. The file must be a regular file reached without a symlink in its last component.
func (s *Store) openRel(op, p string) (*os.File, meta, error) {
	f, err := s.root.Open(p)
	if err != nil {
		return nil, meta{}, mapErr(op, err)
	}
	st, serr := f.Stat()
	lst, lerr := s.root.Lstat(p)
	if serr != nil || lerr != nil || !st.Mode().IsRegular() || !os.SameFile(st, lst) {
		_ = f.Close()
		return nil, meta{}, perr(ports.KindDenied, op, "not a regular object file")
	}
	m, err := readMeta(op, f)
	if err != nil {
		_ = f.Close()
		return nil, meta{}, err
	}
	return f, m, nil
}

func (s *Store) openObject(op string, b objectstore.Bucket, key string) (*os.File, meta, error) {
	dir, name := relPath(b, key)
	f, m, err := s.openRel(op, dir+"/"+name)
	if err == nil && m.Key != key {
		_ = f.Close()
		return nil, meta{}, corrupt(op)
	}
	return f, m, err
}

// Head returns the metadata of the object.
func (s *Store) Head(ctx context.Context, b objectstore.Bucket, key string) (objectstore.Info, error) {
	if err := s.check(ctx, "Head", b, key); err != nil {
		return objectstore.Info{}, err
	}
	f, m, err := s.openObject("Head", b, key)
	if err != nil {
		return objectstore.Info{}, err
	}
	_ = f.Close()
	return m.info(b), nil
}

// Get streams the object (or the range). Info describes the whole object. Reads stop with KindTimeout once ctx ends.
func (s *Store) Get(ctx context.Context, b objectstore.Bucket, key string, o objectstore.GetOpts) (io.ReadCloser, objectstore.Info, error) {
	return s.reader(ctx, b, key, o)
}

func (s *Store) reader(ctx context.Context, b objectstore.Bucket, key string, o objectstore.GetOpts) (io.ReadCloser, objectstore.Info, error) {
	if err := s.check(ctx, "Get", b, key); err != nil {
		return nil, objectstore.Info{}, err
	}
	if o.VersionID != "" {
		return nil, objectstore.Info{}, ports.Unsupported("objectstore", "Get", "capability "+string(objectstore.CapVersioning))
	}
	if err := objectstore.ValidateRange(o.Range); err != nil {
		return nil, objectstore.Info{}, err
	}
	f, m, err := s.openObject("Get", b, key)
	if err != nil {
		return nil, objectstore.Info{}, err
	}
	start, length, err := bounds(o.Range, m.Size)
	if err != nil {
		_ = f.Close()
		return nil, objectstore.Info{}, err
	}
	return &body{ctx: ctx, r: io.NewSectionReader(f, start, length), c: f}, m.info(b), nil
}

// bounds resolves an inclusive range against the size (End is clamped as in HTTP).
func bounds(r *objectstore.Range, size int64) (start, length int64, err error) {
	if r == nil {
		return 0, size, nil
	}
	end := r.End
	if end < 0 || end >= size {
		end = size - 1
	}
	if r.Start > end {
		return 0, 0, ports.Invalid("objectstore", "Get", "range not satisfiable")
	}
	return r.Start, end - r.Start + 1, nil
}

type body struct {
	ctx context.Context
	r   io.Reader
	c   io.Closer
}

func (b *body) Read(p []byte) (int, error) {
	if err := ctxErr(b.ctx, "Get"); err != nil {
		return 0, err
	}
	return b.r.Read(p[:min(len(p), chunk)])
}

func (b *body) Close() error { return b.c.Close() }
