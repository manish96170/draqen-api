package localfs

import (
	"errors"
	"path"
	"syscall"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// commit puts the finished temp file in place under the name lock.
func (s *Store) commit(q putReq, m meta, tmp, dir, name string) error {
	defer s.lock(name)()
	old, st := s.current(q.b, q.key)
	createOnly := q.o.IfNoneMatch || m.Retain != 0
	switch {
	case st != absent && createOnly:
		return perr(ports.KindConflict, "Put", "object exists")
	case st == damaged && s.cfg.BestEffortRetention:
		return perr(ports.KindIntegrity, "Put", "existing object is damaged, retention unknown")
	case st == present && old.locked(s.clk.Now()):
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
	return s.syncDir(dir)
}

type state int

const (
	absent state = iota
	present
	damaged
)

// current reports whether an object file exists and, when it can be read, its metadata. A file whose trailer cannot be read is damaged:
// its retention is unknown.
func (s *Store) current(b objectstore.Bucket, key string) (meta, state) {
	f, m, err := s.openObject("Head", b, key)
	if err == nil {
		_ = f.Close()
		return m, present
	}
	dir, name := relPath(b, key)
	if _, lerr := s.root.Lstat(dir + "/" + name); lerr == nil {
		return meta{}, damaged
	}
	return meta{}, absent
}

// ensureDir creates a shard directory and syncs its parent so the new entry survives a crash.
func (s *Store) ensureDir(dir string) error {
	if _, err := s.root.Lstat(dir); err == nil {
		return nil
	}
	if err := s.root.MkdirAll(dir, 0o700); err != nil {
		return mapErr("Put", err)
	}
	return s.syncDir(path.Dir(dir))
}

// syncDir fsyncs a directory below the root. EINVAL and ENOTSUP (no directory fsync here) are fine; any other failure is an error.
func (s *Store) syncDir(dir string) error {
	d, err := s.root.Open(dir)
	if err != nil {
		return mapErr("Put", err)
	}
	defer func() { _ = d.Close() }()
	return syncErr(d.Sync())
}

func syncErr(err error) error {
	if err == nil || errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTSUP) {
		return nil
	}
	return perr(ports.KindUnavailable, "Put", "directory not synced")
}
