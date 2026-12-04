package idempotency

import "github.com/google/uuid"

func nilUUID(u uuid.UUID) any {
	if u == uuid.Nil {
		return nil
	}
	return u
}

func nilInt(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}

func nilStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// ValidStatus reports whether n is a response status the store accepts; every Store implementation shares it.
func ValidStatus(n int) bool { return n >= 100 && n <= 599 }
