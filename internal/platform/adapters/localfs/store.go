package localfs

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// DefaultMaxPutBytes is the largest body of Put, the same cap as the S3 adapter.
const DefaultMaxPutBytes = 64 << 20

const minSigningKey = 32

// Config configures the adapter. Nothing here is logged.
type Config struct {
	// Root is an absolute directory, created with mode 0700 when missing. It must not be a symlink or accessible to group or others.
	Root string
	// MaxPutBytes is the largest body of Put; 0 means DefaultMaxPutBytes.
	MaxPutBytes int64
	// BestEffortRetention accepts PutOpts.RetainUntil although object_lock is not reported (see package doc).
	BestEffortRetention bool
	// SigningKey (at least 32 random bytes from the secret store) and BaseURL enable PresignGet and PresignUpload; the URLs point at Handler.
	SigningKey []byte
	BaseURL    string
	// UploadCreateOnly marks every signed upload create-only: the handler refuses a second upload to the key (409), so a leaked upload URL
	// cannot replace the object. Without it, a leaked upload URL can overwrite the object until it expires.
	UploadCreateOnly bool
}

// Store implements objectstore.Store on a directory tree.
type Store struct {
	root  *os.Root
	clk   clock.Clock
	cfg   Config
	caps  ports.Caps
	locks [64]sync.Mutex
}

var _ objectstore.Store = (*Store)(nil)

// New validates cfg, prepares the root and the bucket directories and returns the store. Close releases the root handle.
func New(cfg Config, clk clock.Clock) (*Store, error) {
	if clk == nil || cfg.MaxPutBytes < 0 {
		return nil, ports.Invalid("objectstore", "New", "clock or put limit")
	}
	if cfg.MaxPutBytes == 0 {
		cfg.MaxPutBytes = DefaultMaxPutBytes
	}
	if err := checkSigning(&cfg); err != nil {
		return nil, err
	}
	root, err := openRoot(cfg.Root)
	if err != nil {
		return nil, err
	}
	for _, b := range objectstore.Buckets() {
		if err := root.Mkdir(string(b), 0o700); err != nil && !os.IsExist(err) {
			_ = root.Close()
			return nil, mapErr("New", err)
		}
	}
	flags := []ports.Cap{objectstore.CapConditionalPut, objectstore.CapRangeGet}
	s := &Store{root: root, clk: clk, cfg: cfg, caps: ports.NewCaps(flags, nil)}
	if err := s.syncDir("."); err != nil {
		_ = root.Close()
		return nil, err
	}
	return s, nil
}

func checkSigning(cfg *Config) error {
	if len(cfg.SigningKey) == 0 && cfg.BaseURL == "" {
		return nil
	}
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || len(cfg.SigningKey) < minSigningKey || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return ports.Invalid("objectstore", "New", "signing key (32 bytes) and absolute base URL are required together")
	}
	cfg.SigningKey = append([]byte(nil), cfg.SigningKey...)
	cfg.BaseURL = u.String()
	return nil
}

func openRoot(dir string) (*os.Root, error) {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return nil, ports.Invalid("objectstore", "New", "root must be a clean absolute path")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, mapErr("New", err)
	}
	st, err := os.Lstat(dir)
	if err != nil {
		return nil, mapErr("New", err)
	}
	if !st.IsDir() {
		return nil, ports.Invalid("objectstore", "New", "root is not a directory or is a symlink")
	}
	if runtime.GOOS != "windows" && st.Mode().Perm()&0o077 != 0 {
		return nil, perr(ports.KindDenied, "New", "root must not be accessible to group or others (mode 0700)")
	}
	r, err := os.OpenRoot(dir)
	return r, mapErr("New", err)
}

func (*Store) Provider() string { return "localfs" }

func (s *Store) Caps() ports.Caps { return s.caps.Clone() }

// String and GoString keep the root and content out of logs.
func (*Store) String() string   { return "localfs.Store(redacted)" }
func (*Store) GoString() string { return "localfs.Store(redacted)" }

// Close releases the root handle and drops the signing key copy. The store is unusable afterwards.
func (s *Store) Close() error {
	clear(s.cfg.SigningKey)
	return s.root.Close()
}

// Probe checks that the root is writable by creating and removing a scratch file.
func (s *Store) Probe(ctx context.Context) error {
	if err := ctxErr(ctx, "Probe"); err != nil {
		return err
	}
	name := ".probe-" + randHex()
	f, err := s.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return perr(ports.KindUnavailable, "Probe", "root not writable")
	}
	_ = f.Close()
	return mapErr("Probe", s.root.Remove(name))
}
