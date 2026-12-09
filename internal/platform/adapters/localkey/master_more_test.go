package localkey

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func TestEnvNamePolicy(t *testing.T) {
	k := hex.EncodeToString(bytes.Repeat([]byte{1, 2, 3, 4}, 8))
	for _, ok := range []string{"DRAQEN_MASTER_KEY", "DRAQEN_KEYS_1"} {
		t.Setenv(ok, k)
		b, err := New(Config{Dir: filepath.Join(t.TempDir(), "d"), MasterKeyEnv: ok})
		if err != nil {
			t.Errorf("%s refused: %v", ok, err)
			continue
		}
		_ = b.Close()
	}
	for _, bad := range []string{"HOME", "PATH", "PGPASSWORD", "PGSERVICEFILE", "DB_MIGRATE_DSN", "DB_MIGRATE_DSN_X", "DB_APP_DSN", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN",
		"DRAQEN_DB_APP_DSN", "DRAQEN_PGPASSWORD_X", "draqen_master", "DRAQEN_", "DRAQEN_A-B", ""} {
		t.Setenv("DRAQEN_PGPASSWORD_X", k)
		if bad != "" {
			t.Setenv(bad, k)
		}
		_, err := New(Config{Dir: filepath.Join(t.TempDir(), "d"), MasterKeyEnv: bad})
		if err == nil && bad != "DRAQEN_PGPASSWORD_X" {
			t.Errorf("%q accepted", bad)
		}
		if bad != "" && bad != "DRAQEN_PGPASSWORD_X" && os.Getenv(bad) == "" {
			t.Errorf("%q was read and unset although refused", bad)
		}
	}
}

func TestPlaceholderMasterKeysAreRefused(t *testing.T) {
	for name, key := range map[string][]byte{"zero": make([]byte, 32), "ff": bytes.Repeat([]byte{0xff}, 32), "a": bytes.Repeat([]byte{'a'}, 32)} {
		for form, content := range map[string][]byte{"raw": key, "hex": []byte(hex.EncodeToString(key))} {
			b, err := New(Config{Dir: filepath.Join(t.TempDir(), "d"), MasterKeyFile: mk(t, content, 0o400)})
			if err == nil {
				_ = b.Close()
				t.Errorf("%s/%s accepted", name, form)
			}
		}
	}
	almost := make([]byte, 32)
	almost[31] = 1
	if b, err := New(Config{Dir: filepath.Join(t.TempDir(), "d"), MasterKeyFile: mk(t, almost, 0o400)}); err != nil {
		t.Fatalf("non-uniform key refused: %v", err)
	} else {
		_ = b.Close()
	}
}

func TestMasterKeyFileSymlinksAreRefused(t *testing.T) {
	dir := t.TempDir()
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	real := filepath.Join(dir, "real.key")
	_ = os.WriteFile(real, []byte(hex.EncodeToString(k)), 0o400)
	other := t.TempDir()
	cases := map[string]string{"same dir": filepath.Join(dir, "same.lnk"), "other dir": filepath.Join(other, "o.lnk"), "dangling": filepath.Join(dir, "dangling.lnk")}
	targets := map[string]string{"same dir": "real.key", "other dir": real, "dangling": "gone"}
	for name, lnk := range cases {
		if err := os.Symlink(targets[name], lnk); err != nil {
			t.Skip("symlinks unavailable")
		}
		if b, err := New(Config{Dir: filepath.Join(t.TempDir(), "d"), MasterKeyFile: lnk}); err == nil {
			_ = b.Close()
			t.Errorf("%s: symlinked master key accepted", name)
		}
	}
	hard := filepath.Join(dir, "hard.key")
	if os.Link(real, hard) == nil {
		b, err := New(Config{Dir: filepath.Join(t.TempDir(), "d"), MasterKeyFile: hard})
		if err != nil {
			t.Fatalf("a hard link is the same file and must work: %v", err)
		}
		_ = b.Close()
	}
}

func TestKEKFileSymlinkIsRefused(t *testing.T) {
	f := newFixture(t, "k")
	p := filepath.Join(f.dir, fileName("k", 1))
	copyp := filepath.Join(f.dir, "copy.bin")
	b, _ := os.ReadFile(p)
	_ = os.WriteFile(copyp, b, 0o400)
	_ = os.Remove(p)
	if os.Symlink("copy.bin", p) != nil {
		t.Skip("symlinks unavailable")
	}
	if _, _, err := f.box.GenerateDEK(bg, "k", nil); err == nil {
		t.Fatalf("symlinked KEK file accepted: %v", err)
	}
	// the listing skips links; this is the read path a link swapped in after the listing would take
	if _, err := f.box.readKEKFile(fileName("k", 1)); ports.KindOf(err) != ports.KindDenied {
		t.Fatalf("link swapped in after listing was read: %v", err)
	}
}

func TestDirectorySyncErrorClassification(t *testing.T) {
	for _, ok := range []error{nil, syscall.EINVAL, syscall.ENOTSUP, &os.PathError{Op: "sync", Err: syscall.EINVAL}} {
		if syncErr(ok) != nil {
			t.Errorf("%v must be tolerated", ok)
		}
	}
	for _, bad := range []error{syscall.EIO, syscall.ENOSPC, errors.New("x /secret/path")} {
		if err := syncErr(bad); ports.KindOf(err) != ports.KindUnavailable {
			t.Errorf("%v: %v", bad, err)
		}
	}
}
