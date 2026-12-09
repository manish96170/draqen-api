package localfs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

type putReq struct {
	b       objectstore.Bucket
	key     string
	r       io.Reader
	o       objectstore.PutOpts
	max     int64
	wantSHA string
	retain  int64
}

// Put writes the object atomically: the body goes to a temporary file in the target directory, is synced, and then replaces the old object
// by rename (or, create-only, is linked into place, so exactly one of several racing writers wins). RetainUntil makes the write create-only.
func (s *Store) Put(ctx context.Context, b objectstore.Bucket, key string, r io.Reader, o objectstore.PutOpts) (objectstore.Info, error) {
	return s.ingest(ctx, putReq{b: b, key: key, r: r, o: o, max: s.cfg.MaxPutBytes})
}

func (s *Store) ingest(ctx context.Context, q putReq) (objectstore.Info, error) {
	if err := s.check(ctx, "Put", q.b, q.key); err != nil {
		return objectstore.Info{}, err
	}
	if q.r == nil {
		return objectstore.Info{}, ports.Invalid("objectstore", "Put", "nil reader")
	}
	var err error
	if q.retain, err = s.retention(q.o); err != nil {
		return objectstore.Info{}, err
	}
	dir, name := relPath(q.b, q.key)
	if err := s.root.MkdirAll(dir, 0o700); err != nil {
		return objectstore.Info{}, mapErr("Put", err)
	}
	tmp := dir + "/" + tmpPrefix + randHex()
	defer func() { _ = s.root.Remove(tmp) }()
	m, err := s.writeTemp(ctx, q, tmp)
	if err != nil {
		return objectstore.Info{}, err
	}
	if err := s.commit(q, m, tmp, dir, name); err != nil {
		return objectstore.Info{}, err
	}
	return m.info(q.b), nil
}

// retention validates the options and returns the retention date in unix nanoseconds (0 for none).
func (s *Store) retention(o objectstore.PutOpts) (int64, error) {
	if o.SSE != "" {
		return 0, ports.Unsupported("objectstore", "Put", "capability "+string(objectstore.CapServerSideEncryption))
	}
	if o.RetainUntil.IsZero() {
		return 0, nil
	}
	if !s.cfg.BestEffortRetention {
		return 0, ports.Unsupported("objectstore", "Put", "capability "+string(objectstore.CapObjectLock))
	}
	if !o.RetainUntil.After(s.clk.Now()) {
		return 0, ports.Invalid("objectstore", "Put", "RetainUntil must be in the future")
	}
	return o.RetainUntil.UnixNano(), nil
}

// writeTemp streams the body into tmp (mode 0600, never overwriting) and syncs it. It removes nothing: the caller's defer does.
func (s *Store) writeTemp(ctx context.Context, q putReq, tmp string) (meta, error) {
	f, err := s.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return meta{}, mapErr("Put", err)
	}
	h, n, err := copyBody(ctx, f, q)
	if err == nil && q.wantSHA != "" && hex.EncodeToString(h) != q.wantSHA {
		err = ports.Invalid("objectstore", "Put", "SHA-256 mismatch")
	}
	m := meta{Key: q.key, CT: q.o.ContentType, Size: n, ETag: hex.EncodeToString(h), Mod: s.clk.Now().UnixNano(), Retain: q.retain}
	if err == nil {
		err = writeTrailer(f, m)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return m, mapErr("Put", err)
}

func copyBody(ctx context.Context, f *os.File, q putReq) (sum []byte, n int64, err error) {
	h, buf := sha256.New(), make([]byte, chunk)
	for {
		if err := ctx.Err(); err != nil {
			return nil, n, err
		}
		k, rerr := q.r.Read(buf)
		n += int64(k)
		if n > q.max {
			return nil, n, perr(ports.KindLimit, "Put", "object too large")
		}
		h.Write(buf[:k])
		if _, werr := f.Write(buf[:k]); werr != nil {
			return nil, n, werr
		}
		if rerr == io.EOF {
			return h.Sum(nil), n, nil
		}
		if rerr != nil {
			return nil, n, rerr
		}
	}
}

// commit puts the finished temp file in place under the name lock.
func (s *Store) commit(q putReq, m meta, tmp, dir, name string) error {
	defer s.lock(name)()
	old, exists := s.current(q.b, q.key)
	createOnly := q.o.IfNoneMatch || m.Retain != 0
	switch {
	case exists && createOnly:
		return perr(ports.KindConflict, "Put", "object exists")
	case exists && old.locked(s.clk.Now()):
		return perr(ports.KindConflict, "Put", "object locked")
	}
	final := dir + "/" + name
	var err error
	if createOnly {
		err = s.root.Link(tmp, final)
	} else {
		err = s.root.Rename(tmp, final)
	}
	if err != nil {
		return mapErr("Put", err)
	}
	s.syncDir(dir)
	return nil
}

// current reports whether an object file exists and, when it can be read, its metadata. A damaged file counts as existing and unlocked.
func (s *Store) current(b objectstore.Bucket, key string) (meta, bool) {
	f, m, err := s.openObject("Head", b, key)
	if err == nil {
		_ = f.Close()
		return m, true
	}
	dir, name := relPath(b, key)
	_, lerr := s.root.Lstat(dir + "/" + name)
	return meta{}, lerr == nil
}

func (s *Store) syncDir(dir string) {
	if d, err := s.root.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}
