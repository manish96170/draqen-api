package teams

import (
	"errors"
	"testing"
)

func TestNormalizeKey(t *testing.T) {
	for in, want := range map[string]error{"dq": nil, " Ab1 ": nil, "A": ErrBadKey, "1AB": ErrBadKey, "ABCDEFGHIJK": ErrBadKey, "A_B": ErrBadKey, "api": ErrKeyReserved, "SYNC": ErrKeyReserved} {
		if _, err := NormalizeKey(in); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", in, err, want)
		}
	}
}
