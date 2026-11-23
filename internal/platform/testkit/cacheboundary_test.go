package testkit

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

func TestAssertRejectsErrorKeysAcceptsGuardedCache(t *testing.T) {
	guard := func(k string) error {
		if tenantcache.IsErrorKey(k) {
			return errors.New("error key")
		}
		return nil
	}
	AssertRejectsErrorKeys(t, guard, guard)
}

type recorder struct {
	testing.TB
	failed bool
}

func (r *recorder) Errorf(string, ...any) { r.failed = true }
func (r *recorder) Helper()               {}

func TestAssertRejectsErrorKeysCatchesUnguardedCache(t *testing.T) {
	open := func(string) error { return nil }
	r := &recorder{TB: t}
	AssertRejectsErrorKeys(r, open, open)
	if !r.failed {
		t.Fatal("an unguarded cache must fail the contract")
	}
}
