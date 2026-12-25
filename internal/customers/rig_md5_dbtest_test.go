//go:build dbtest

package customers_test

import (
	"crypto/md5"
	"encoding/hex"
)

// md5uuid is Postgres md5(text)::uuid.
func md5uuid(s string) string {
	h := md5.Sum([]byte(s))
	x := hex.EncodeToString(h[:])
	return x[:8] + "-" + x[8:12] + "-" + x[12:16] + "-" + x[16:20] + "-" + x[20:]
}
