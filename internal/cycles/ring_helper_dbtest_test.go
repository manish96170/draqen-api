//go:build dbtest

package cycles_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
)

var (
	testKey  = []byte("0123456789abcdef0123456789abcdef")
	testKey2 = []byte("fedcba9876543210fedcba9876543210")
)

func ringOf(t *testing.T, cur []byte, prev ...[]byte) *cursorkey.Ring {
	t.Helper()
	r, err := cursorkey.New(cur, prev...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
