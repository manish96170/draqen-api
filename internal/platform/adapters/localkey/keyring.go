package localkey

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

const (
	tmpPrefix  = ".tmp-"
	fileMagic  = "DQLK1"
	nonceBytes = 12
)

func ctxErr(ctx context.Context, op string) error {
	if err := ctx.Err(); err != nil {
		return &ports.Error{Kind: ports.KindTimeout, Port: "keybox", Op: op, Cause: err}
	}
	return nil
}

func openDir(dir string) (*os.Root, error) {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return nil, perr(ports.KindInvalid, "New", "key directory must be a clean absolute path")
	}
	_, statErr := os.Lstat(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, perr(ports.KindUnavailable, "New", "key directory unavailable")
	}
	if statErr != nil {
		if err := syncParent(dir); err != nil {
			return nil, err
		}
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() {
		return nil, perr(ports.KindInvalid, "New", "key directory is not a directory or is a symlink")
	}
	if runtime.GOOS != "windows" && st.Mode().Perm()&0o077 != 0 {
		return nil, perr(ports.KindDenied, "New", "key directory must have mode 0700")
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, perr(ports.KindUnavailable, "New", "key directory unavailable")
	}
	return r, nil
}

type entry struct {
	file    string
	version uint32
}

func prefixOf(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:]) + ".v"
}

func fileName(id string, version uint32) string {
	return fmt.Sprintf("%s%08d.kek", prefixOf(id), version)
}

// list returns every KEK file in the directory (any id), unordered.
func (b *Box) list() ([]entry, error) {
	d, err := b.root.Open(".")
	if err != nil {
		return nil, perr(ports.KindUnavailable, "list", "key directory unavailable")
	}
	defer func() { _ = d.Close() }()
	es, err := d.ReadDir(-1)
	if err != nil {
		return nil, perr(ports.KindUnavailable, "list", "key directory unavailable")
	}
	var out []entry
	for _, e := range es {
		if v, ok := parseName(e.Name()); ok && e.Type().IsRegular() {
			out = append(out, entry{e.Name(), v})
		}
	}
	return out, nil
}

func parseName(n string) (uint32, bool) {
	rest, ok := strings.CutSuffix(n, ".kek")
	i := strings.LastIndex(rest, ".v")
	if !ok || i != 64 {
		return 0, false
	}
	v, err := strconv.ParseUint(rest[i+2:], 10, 32)
	return uint32(v), err == nil && v > 0
}

// latest returns the highest stored version of one KEK id (0 when the id has no file).
func (b *Box) latest(id string) (uint32, error) {
	all, err := b.list()
	var top uint32
	for _, e := range all {
		if strings.HasPrefix(e.file, prefixOf(id)) && e.version > top {
			top = e.version
		}
	}
	return top, err
}

func newNonce() []byte {
	n := make([]byte, nonceBytes)
	_, _ = rand.Read(n)
	return n
}

// syncParent fsyncs the parent of a directory this process just created.
func syncParent(dir string) error {
	p, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return perr(ports.KindUnavailable, "New", "key directory not synced")
	}
	defer func() { _ = p.Close() }()
	return syncDir(p, ".")
}
