package settings

import (
	"strings"
	"testing"
)

// R3-01: the accepted numeric domain is closed under the normalisation PostgreSQL jsonb applies (exponent forms are written out in full).
func TestNumberDomainIsClosedUnderJSONBExpansion(t *testing.T) {
	zeros := func(n int) string { return strings.Repeat("0", n) }
	ok := []string{"1e400", "1e-400", "-1e400", "1.5e-400", "1" + zeros(400), "0." + zeros(399) + "1", "1" + zeros(799), "0." + zeros(799) + "1", "1e0", "123456789e400"}
	bad := []string{"1e401", "1e-401", "1e1000000000", "1" + zeros(1000), "0." + zeros(1000) + "1", "1" + strings.Repeat("2", 400) + "e1"}
	for _, n := range ok {
		if !numberBounded(n) {
			t.Errorf("%.30s (len %d) must be accepted", n, len(n))
		}
	}
	for _, n := range bad {
		if numberBounded(n) {
			t.Errorf("%.30s (len %d) must be refused", n, len(n))
		}
	}
}
