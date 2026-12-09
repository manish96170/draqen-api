package localfs

import (
	"crypto/rand"
	"path/filepath"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports/conformance"
)

// conformanceStore builds a fresh store for the shared I49 suite. Retention stays off (the port doc default), so the suite checks that it
// is refused; best-effort retention is covered by retention_test.go.
func conformanceStore(t conformance.T, mut ...func(*Config)) conformance.ObjectStoreSubject {
	clk := clock.Fake(t0)
	cfg := Config{Root: filepath.Join(t.TempDir(), "objects")}
	for _, m := range mut {
		m(&cfg)
	}
	s, err := New(cfg, clk)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return conformance.ObjectStoreSubject{Store: s, Now: clk.Now, Advance: clk.Advance}
}

func TestObjectStoreConformance(t *testing.T) {
	conformance.RunObjectStore(t, func(t conformance.T) conformance.ObjectStoreSubject { return conformanceStore(t) })
}

func TestObjectStoreConformanceSigned(t *testing.T) {
	conformance.RunObjectStore(t, func(t conformance.T) conformance.ObjectStoreSubject {
		return conformanceStore(t, func(c *Config) {
			c.SigningKey = make([]byte, 32)
			_, _ = rand.Read(c.SigningKey)
			c.BaseURL = "https://files.example.test/o"
		})
	})
}
