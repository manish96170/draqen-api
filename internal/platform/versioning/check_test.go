package versioning

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func TestCheck(t *testing.T) {
	three, four := 3, 4
	if Check(3, nil, "x") != nil || Check(3, &three, "x") != nil {
		t.Fatal("absent or equal expected_version passes")
	}
	err := Check(3, &four, map[string]int{"version": 3})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.CodeConflict || ae.Status != 409 || ae.Extensions["current"] == nil {
		t.Fatalf("mismatch must be 409 conflict with current: %#v", err)
	}
	if err := Check(3, &four, nil); !errors.As(err, &ae) || ae.Extensions["current"] != nil {
		t.Fatal("nil current gives the generic conflict (D-07)")
	}
}
