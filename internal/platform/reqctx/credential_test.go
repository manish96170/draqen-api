package reqctx

import (
	"testing"
	"time"
)

func TestCredentialExpiredAtBoundary(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		exp  time.Time
		want bool
	}{
		{"zero is none", time.Time{}, false},
		{"far future", now.Add(time.Hour), false},
		{"one ns before", now.Add(time.Nanosecond), false},
		{"exactly now", now, true},
		{"one ns past", now.Add(-time.Nanosecond), true},
		{"long past", now.Add(-time.Hour), true},
	}
	for _, c := range cases {
		if got := (Credential{Kind: "api_key", ExpiresAt: c.exp}).ExpiredAt(now); got != c.want {
			t.Errorf("%s: ExpiredAt=%v, want %v", c.name, got, c.want)
		}
	}
}

func TestCredentialZeroValueHasNoExpiry(t *testing.T) {
	var c Credential
	if c.ExpiredAt(time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)) || !c.ExpiresAt.IsZero() {
		t.Fatal("the zero Credential must never expire")
	}
}
