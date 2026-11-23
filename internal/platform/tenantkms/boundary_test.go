package tenantkms_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/tenantkms"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestCacheBoundaryRejectsErrorKeys(t *testing.T) {
	var c tenantkms.BoundaryCache
	testkit.AssertRejectsErrorKeys(t, c.Get, c.Put)
	if c.Len() != 1 {
		t.Fatalf("error key stored: %d entries", c.Len())
	}
}
