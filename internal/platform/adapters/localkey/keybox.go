package localkey

import (
	"context"
	"crypto/cipher"
	"os"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/keybox"
)

// Config names where the keys live. Exactly one of MasterKeyFile and MasterKeyEnv is set; the key itself is never part of the config.
type Config struct {
	// Dir is the absolute key directory, created with mode 0700 when missing.
	Dir string
	// MasterKeyFile is the absolute path of a regular file (mode 0400 or 0600, not a symlink) holding the 32-byte master key as raw bytes,
	// 64 hex characters or base64.
	MasterKeyFile string
	// MasterKeyEnv is the name of an environment variable holding the master key as 64 hex characters or base64.
	MasterKeyEnv string
}

// Box implements keybox.Box over a key directory.
type Box struct {
	root   *os.Root
	master []byte
	aead   cipher.AEAD
	mu     sync.Mutex
}

var _ keybox.Box = (*Box)(nil)

// New loads and checks the master key, opens the key directory and returns the box. Close wipes the master key.
func New(cfg Config) (*Box, error) {
	master, err := loadMaster(cfg)
	if err != nil {
		return nil, err
	}
	aead, err := newGCM(master)
	if err != nil {
		clear(master)
		return nil, err
	}
	root, err := openDir(cfg.Dir)
	if err != nil {
		clear(master)
		return nil, err
	}
	return &Box{root: root, master: master, aead: aead}, nil
}

func (*Box) Provider() string { return "localfile" }

func (*Box) Caps() ports.Caps { return ports.NewCaps([]ports.Cap{keybox.CapRotation}, nil) }

// String and GoString keep key material out of logs.
func (*Box) String() string   { return "localkey.Box(redacted)" }
func (*Box) GoString() string { return "localkey.Box(redacted)" }

// Close wipes the master key (best effort) and releases the directory. The box is unusable afterwards.
func (b *Box) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	clear(b.master)
	return b.root.Close()
}

// Probe lists the key directory and, when it holds a KEK, decrypts one to prove the master key matches the directory.
func (b *Box) Probe(ctx context.Context) error {
	if err := ctxErr(ctx, "Probe"); err != nil {
		return err
	}
	names, err := b.list()
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return nil
	}
	kek, err := b.readKEKFile(names[0].file)
	clear(kek)
	return err
}
