package localkey

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func mk(t *testing.T, content []byte, mode os.FileMode) string {
	p := filepath.Join(t.TempDir(), "m")
	if err := os.WriteFile(p, content, mode); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(p, mode)
	return p
}

func TestMasterKeyFileForms(t *testing.T) {
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	forms := map[string][]byte{"raw": k, "hex": []byte(hex.EncodeToString(k) + "\n"), "base64": []byte(base64.StdEncoding.EncodeToString(k))}
	for name, c := range forms {
		b, err := New(Config{Dir: filepath.Join(t.TempDir(), "d"), MasterKeyFile: mk(t, c, 0o400)})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		_ = b.Close()
	}
}

func TestMasterKeyFileChecks(t *testing.T) {
	k := []byte(strings.Repeat("ab12", 16))
	cfg := func(f string) Config { return Config{Dir: filepath.Join(t.TempDir(), "d"), MasterKeyFile: f} }
	bad := map[string]string{
		"relative":  "master.key",
		"missing":   filepath.Join(t.TempDir(), "none"),
		"short":     mk(t, []byte("abcd"), 0o400),
		"too big":   mk(t, make([]byte, 5000), 0o400),
		"not hex":   mk(t, []byte(strings.Repeat("zz", 32)), 0o400),
		"directory": t.TempDir(),
	}
	if runtime.GOOS != "windows" {
		bad["group readable"] = mk(t, k, 0o640)
		bad["world readable"] = mk(t, k, 0o644)
		bad["executable"] = mk(t, k, 0o700)
		real := mk(t, k, 0o400)
		link := real + ".lnk"
		if os.Symlink(real, link) == nil {
			bad["symlink"] = link
		}
	}
	for name, f := range bad {
		if b, err := New(cfg(f)); err == nil {
			_ = b.Close()
			t.Errorf("%s accepted", name)
		} else if strings.Contains(err.Error(), "ab12") {
			t.Errorf("%s: error shows key", name)
		}
	}
	if b, err := New(cfg(mk(t, k, 0o600))); err != nil {
		t.Errorf("0600 refused: %v", err)
	} else {
		_ = b.Close()
	}
}

func TestMasterKeyFromEnv(t *testing.T) {
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	t.Setenv("DRAQEN_TEST_MASTER", hex.EncodeToString(k))
	t.Setenv("DRAQEN_TEST_RAW", strings.Repeat("x", 32))
	t.Setenv("DRAQEN_TEST_EMPTY", "")
	dir := func() string { return filepath.Join(t.TempDir(), "d") }
	if b, err := New(Config{Dir: dir(), MasterKeyEnv: "DRAQEN_TEST_MASTER"}); err != nil {
		t.Fatal(err)
	} else {
		_ = b.Close()
	}
	if _, ok := os.LookupEnv("DRAQEN_TEST_MASTER"); ok {
		t.Fatal("master key variable not unset after reading")
	}
	t.Setenv("DRAQEN_TEST_MASTER", hex.EncodeToString(k))
	for name, c := range map[string]Config{
		"raw env text": {Dir: dir(), MasterKeyEnv: "DRAQEN_TEST_RAW"},
		"empty":        {Dir: dir(), MasterKeyEnv: "DRAQEN_TEST_EMPTY"},
		"unset":        {Dir: dir(), MasterKeyEnv: "DRAQEN_TEST_UNSET"},
		"both":         {Dir: dir(), MasterKeyEnv: "DRAQEN_TEST_MASTER", MasterKeyFile: "/x"},
		"neither":      {Dir: dir()},
	} {
		if b, err := New(c); err == nil {
			_ = b.Close()
			t.Errorf("%s accepted", name)
		} else if ports.KindOf(err) == "" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestKeyDirectoryChecks(t *testing.T) {
	f := newFixture(t)
	base := t.TempDir()
	open := filepath.Join(base, "open")
	_ = os.Mkdir(open, 0o755)
	_ = os.Chmod(open, 0o755)
	link := filepath.Join(base, "link")
	_ = os.Symlink(base, link)
	for name, d := range map[string]string{"relative": "keys", "wide": open, "symlink": link, "unclean": base + "/x/../y"} {
		if b, err := New(Config{Dir: d, MasterKeyFile: f.file}); err == nil {
			_ = b.Close()
			t.Errorf("%s accepted", name)
		}
	}
}
