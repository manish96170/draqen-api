package localkey

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

var bg = context.Background()

type fixture struct {
	box    *Box
	dir    string
	master []byte
	file   string
}

func newFixture(t testing.TB, kids ...string) *fixture {
	t.Helper()
	base := t.TempDir()
	master := make([]byte, 32)
	_, _ = rand.Read(master)
	file := filepath.Join(base, "master.key")
	if err := os.WriteFile(file, []byte(hex.EncodeToString(master)+"\n"), 0o400); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "keys")
	b, err := New(Config{Dir: dir, MasterKeyFile: file})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	for _, id := range kids {
		if _, err := b.CreateKEK(bg, id); err != nil {
			t.Fatal(err)
		}
	}
	return &fixture{box: b, dir: dir, master: master, file: file}
}
