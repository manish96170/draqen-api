package testkit

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

// AssertRejectsErrorKeys is the contract test for the cache boundary (U48, U52): get and put must return an error for every
// tenantcache error key (nil workspace, empty kind) and must accept a valid key (tenantcache doc.go).
func AssertRejectsErrorKeys(t testing.TB, get, put func(key string) error) {
	t.Helper()
	bad := []string{tenantcache.Key(uuid.Nil, "k"), tenantcache.Key(ids.New(), "")}
	for _, k := range bad {
		if !tenantcache.IsErrorKey(k) {
			t.Fatalf("setup: %q is not an error key", k)
		}
		if get(k) == nil || put(k) == nil {
			t.Errorf("cache boundary accepted error key %q", k)
		}
	}
	ok := tenantcache.MustKey(ids.New(), "k", "p")
	if err := put(ok); err != nil {
		t.Errorf("valid key rejected on put: %v", err)
	}
	if err := get(ok); err != nil {
		t.Errorf("valid key rejected on get: %v", err)
	}
}
