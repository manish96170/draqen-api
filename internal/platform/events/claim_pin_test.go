package events

import (
	"crypto/md5" // #nosec G501 -- the fingerprint of a reviewed function body, not a security primitive
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

// The pinned body is exactly the one migration 650 installs (48 h). The 24 h body of migration 520 is not pinned: a body that is stale after 650
// must fail the contract (U85-R2-02).
func TestClaimPinMatchesMigration650(t *testing.T) {
	b, err := os.ReadFile("../../../db/migrations/platform/20260101000650_consumer_inbox_window.sql")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, "CREATE OR REPLACE FUNCTION ops.claim_consumer_inbox")
	if i < 0 {
		t.Fatal("migration 650 does not define the function")
	}
	i += strings.Index(s[i:], "$f$") + 3
	body := regexp.MustCompile(`\s+`).ReplaceAllString(s[i:i+strings.Index(s[i:], "$f$")], " ")
	if got := fmt.Sprintf("%x", md5.Sum([]byte(strings.TrimSpace(body)))); got != claimInboxMD5 {
		t.Errorf("pin %s, migration 650 installs %s", claimInboxMD5, got)
	}
	if !strings.Contains(body, "interval '48 hours'") {
		t.Error("migration 650 does not carry the 48 hour window")
	}
}
