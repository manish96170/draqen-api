package localkey

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
)

var bg = context.Background()

type fixture struct {
	box    *Box
	dir    string
	master []byte
	file   string
}

// tb is the part of testing.TB that fixtures use; the conformance factory passes a conformance.T.
type tb interface {
	Helper()
	Fatalf(format string, args ...any)
	TempDir() string
	Cleanup(func())
}

func newFixture(t tb, kids ...string) *fixture {
	t.Helper()
	base := t.TempDir()
	master := make([]byte, 32)
	_, _ = rand.Read(master)
	file := filepath.Join(base, "master.key")
	if err := os.WriteFile(file, []byte(hex.EncodeToString(master)+"\n"), 0o400); err != nil {
		t.Fatalf("%v", err)
	}
	dir := filepath.Join(base, "keys")
	b, err := New(Config{Dir: dir, MasterKeyFile: file})
	if err != nil {
		t.Fatalf("%v", err)
	}
	t.Cleanup(func() { _ = b.Close() })
	for _, id := range kids {
		if _, err := b.CreateKEK(bg, id); err != nil {
			t.Fatalf("%v", err)
		}
	}
	return &fixture{box: b, dir: dir, master: master, file: file}
}
