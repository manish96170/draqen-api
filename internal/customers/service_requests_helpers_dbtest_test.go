//go:build dbtest

package customers_test

import (
	"encoding/json"
	"errors"
	"strconv"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// httpStatus is the status of an apperr as text ("" for another error, "200" for nil).
func httpStatus(err error) string {
	if err == nil {
		return "200"
	}
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return strconv.Itoa(ae.Status)
	}
	return ""
}

// currentOf is the JSON of extensions.current of a 409, "" when there is none.
func currentOf(t *testing.T, err error) string {
	t.Helper()
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Extensions["current"] == nil {
		return ""
	}
	b, _ := json.Marshal(ae.Extensions["current"])
	return string(b)
}
