package db

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// The opt-in smoke reports failures with sqlState only. A marker secret placed in connection and server errors must never come out.
func TestSqlStateNeverCarriesErrorText(t *testing.T) {
	const marker = "MARKER-s3cret-host.example.invalid"
	for name, err := range map[string]error{
		"dial":    fmt.Errorf("failed to connect to postgres://u:%s@h/db: %w", marker, errors.New("refused")),
		"connect": &pgconn.ConnectError{Config: &pgconn.Config{Host: marker}},
		"pg":      &pgconn.PgError{Code: "28P01", Message: "password " + marker, Detail: marker},
	} {
		got := sqlState(err)
		if got != "" && got != "28P01" {
			t.Errorf("%s: unexpected sqlstate %q", name, got)
		}
		if got == marker {
			t.Errorf("%s: leaked", name)
		}
	}
}
