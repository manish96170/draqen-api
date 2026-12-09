package localkey

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"syscall"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/keybox"
)

// kekAAD binds a stored KEK to the hash of its id and to its version, so a file renamed to another id or version does not decrypt.
func kekAAD(file string) []byte {
	v, _ := parseName(file)
	return binary.BigEndian.AppendUint32([]byte("draqen-localkey-kek-v1\x00"+file[:64]), v)
}

// readKEKFile returns the plain KEK stored in file (the caller wipes it). The file must be a regular file with mode 0400 or 0600.
func (b *Box) readKEKFile(file string) ([]byte, error) {
	f, err := b.root.Open(file)
	if err != nil {
		return nil, perr(ports.KindUnavailable, "kek", "key file unreadable")
	}
	defer func() { _ = f.Close() }()
	st, serr := f.Stat()
	lst, lerr := b.root.Lstat(file)
	if serr != nil || lerr != nil || !st.Mode().IsRegular() || !os.SameFile(st, lst) || !ownerOnly(st.Mode()) {
		return nil, perr(ports.KindDenied, "kek", "key file must be a regular file with mode 0400 or 0600")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 1024))
	if err != nil || len(raw) < len(fileMagic)+nonceBytes || string(raw[:len(fileMagic)]) != fileMagic {
		return nil, perr(ports.KindIntegrity, "kek", "key file damaged")
	}
	body := raw[len(fileMagic):]
	kek, err := b.aead.Open(nil, body[:nonceBytes], body[nonceBytes:], kekAAD(file))
	if err != nil || len(kek) != keybox.DEKBytes {
		clear(kek)
		return nil, perr(ports.KindIntegrity, "kek", "key file damaged or master key mismatch")
	}
	return kek, nil
}

// writeKEK stores a new KEK version create-only: the file is written, synced and linked into place, so a version is never replaced.
func (b *Box) writeKEK(id string, version uint32, kek []byte) error {
	file := fileName(id, version)
	nonce := newNonce()
	blob := append([]byte(fileMagic), nonce...)
	blob = b.aead.Seal(blob, nonce, kek, kekAAD(file))
	tmp := tmpPrefix + file + "." + hexRand()
	f, err := b.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o400)
	if err != nil {
		return perr(ports.KindUnavailable, "kek", "key directory not writable")
	}
	defer func() { _ = b.root.Remove(tmp) }()
	_, werr := f.Write(blob)
	if serr := f.Sync(); werr == nil {
		werr = serr
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return perr(ports.KindUnavailable, "kek", "key file not written")
	}
	if err := b.root.Link(tmp, file); err != nil {
		return perr(ports.KindConflict, "kek", "key version exists")
	}
	return syncDir(b.root, ".")
}

func hexRand() string {
	var r [8]byte
	_, _ = rand.Read(r[:])
	return hex.EncodeToString(r[:])
}

// syncDir fsyncs a directory below root so a new entry survives a crash. EINVAL and ENOTSUP (no directory fsync on this file system) are fine.
func syncDir(root *os.Root, dir string) error {
	d, err := root.Open(dir)
	if err != nil {
		return perr(ports.KindUnavailable, "kek", "key directory not synced")
	}
	defer func() { _ = d.Close() }()
	return syncErr(d.Sync())
}

func syncErr(err error) error {
	if err == nil || errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTSUP) {
		return nil
	}
	return perr(ports.KindUnavailable, "kek", "key directory not synced")
}
