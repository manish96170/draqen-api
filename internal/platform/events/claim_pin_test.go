package events

import (
	"crypto/md5" // #nosec G501 -- the fingerprint of a reviewed function body, not a security primitive
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const migrations = "../../../db/migrations/platform/"

func bodyMD5(t *testing.T, file, create string) string {
	t.Helper()
	b, err := os.ReadFile(migrations + file)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, create)
	if i < 0 {
		t.Fatalf("%s: %q not found", file, create)
	}
	i += strings.Index(s[i:], "$f$") + 3
	body := s[i : i+strings.Index(s[i:], "$f$")]
	return fmt.Sprintf("%x", md5.Sum([]byte(strings.TrimSpace(regexp.MustCompile(`\s+`).ReplaceAllString(body, " ")))))
}

// The two pinned bodies are exactly the ones the migrations install: 520 (24 h, previous) and 650 (48 h, current).
func TestClaimPinsMatchTheMigrations(t *testing.T) {
	if got := bodyMD5(t, "20260101000520_limiter_relay_grants.sql", "CREATE FUNCTION ops.claim_consumer_inbox"); got != claimInboxMD5Prev {
		t.Errorf("previous pin %s, migration 520 installs %s", claimInboxMD5Prev, got)
	}
	if got := bodyMD5(t, "20260101000650_consumer_inbox_window.sql", "CREATE OR REPLACE FUNCTION ops.claim_consumer_inbox"); got != claimInboxMD5 {
		t.Errorf("current pin %s, migration 650 installs %s", claimInboxMD5, got)
	}
	if claimInboxPins != claimInboxMD5+","+claimInboxMD5Prev || strings.Count(claimInboxPins, ",") != 1 {
		t.Errorf("the contract must list exactly the current and the previous body: %s", claimInboxPins)
	}
}

// Removal test of the transition: once the contract migration of the window exists, the previous body must no longer be accepted.
func TestPreviousClaimBodyExpires(t *testing.T) {
	if m, _ := filepath.Glob(migrations + "*_consumer_inbox_window.contract.sql"); len(m) == 0 {
		return
	}
	if strings.Contains(claimInboxPins, claimInboxMD5Prev) {
		t.Fatal("the contract migration of the 48 hour window exists: remove claimInboxMD5Prev from claimInboxPins")
	}
}
