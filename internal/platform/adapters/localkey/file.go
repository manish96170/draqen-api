package localkey

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/keybox"
)

const maxMasterFile = 4096

func perr(kind ports.Kind, op, detail string) error {
	return &ports.Error{Kind: kind, Port: "keybox", Op: op, Detail: detail}
}

func newGCM(key []byte) (cipher.AEAD, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, perr(ports.KindInvalid, "New", "key length")
	}
	return cipher.NewGCM(blk)
}

// ownerOnly reports whether the mode has no group, other or execute bits (0400 and 0600 pass).
func ownerOnly(m os.FileMode) bool { return runtime.GOOS == "windows" || m.Perm()&0o177 == 0 }

func loadMaster(cfg Config) ([]byte, error) {
	if (cfg.MasterKeyFile == "") == (cfg.MasterKeyEnv == "") {
		return nil, perr(ports.KindInvalid, "New", "set exactly one of the master key file and the master key variable")
	}
	var raw []byte
	var err error
	if cfg.MasterKeyFile != "" {
		raw, err = readMasterFile(cfg.MasterKeyFile)
	} else {
		raw = []byte(os.Getenv(cfg.MasterKeyEnv))
	}
	defer clear(raw)
	if err != nil {
		return nil, err
	}
	return parseMaster(raw, cfg.MasterKeyFile != "")
}

func readMasterFile(path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, perr(ports.KindInvalid, "New", "master key file must be an absolute path")
	}
	d, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, perr(ports.KindUnavailable, "New", "master key file unreadable")
	}
	defer func() { _ = d.Close() }()
	name := filepath.Base(path)
	lst, lerr := d.Lstat(name)
	f, oerr := d.Open(name)
	if lerr != nil || oerr != nil {
		return nil, perr(ports.KindUnavailable, "New", "master key file unreadable")
	}
	defer func() { _ = f.Close() }()
	st, serr := f.Stat()
	if serr != nil || !st.Mode().IsRegular() || !os.SameFile(st, lst) {
		return nil, perr(ports.KindInvalid, "New", "master key file must be a regular file, not a symlink")
	}
	if !ownerOnly(st.Mode()) {
		return nil, perr(ports.KindDenied, "New", "master key file must have mode 0400 or 0600")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxMasterFile+1))
	if err != nil || len(raw) > maxMasterFile {
		clear(raw)
		return nil, perr(ports.KindInvalid, "New", "master key file unreadable or too large")
	}
	return raw, nil
}

// parseMaster accepts exactly 32 raw bytes (files only; an environment value is text), or 64 hex characters, or base64 of 32 bytes (surrounding white space is ignored for the text forms).
func parseMaster(raw []byte, allowRaw bool) ([]byte, error) {
	if allowRaw && len(raw) == keybox.DEKBytes {
		return append([]byte(nil), raw...), nil
	}
	txt := strings.TrimSpace(string(raw))
	if k, err := hex.DecodeString(txt); err == nil && len(k) == keybox.DEKBytes {
		return k, nil
	}
	if k, err := base64.StdEncoding.DecodeString(txt); err == nil && len(k) == keybox.DEKBytes {
		return k, nil
	}
	return nil, perr(ports.KindInvalid, "New", "master key must be 32 bytes (raw, 64 hex characters or base64)")
}
