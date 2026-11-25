package lintkit

import (
	"errors"
	"io/fs"
	"testing"
)

func TestRetryMissing(t *testing.T) {
	n := 0
	v, err := RetryMissing("x", func() (int, error) {
		n++
		if n == 1 {
			return 0, &fs.PathError{Op: "open", Path: "p", Err: fs.ErrNotExist}
		}
		return 7, nil
	})
	if err != nil || v != 7 || n != 2 {
		t.Fatalf("v=%d err=%v n=%d", v, err, n)
	}
	n = 0
	_, err = RetryMissing("x", func() (int, error) { n++; return 0, fs.ErrNotExist })
	if !errors.Is(err, fs.ErrNotExist) || n != 2 {
		t.Fatalf("err=%v n=%d", err, n)
	}
	n = 0
	_, err = RetryMissing("x", func() (int, error) { n++; return 0, errors.New("boom") })
	if err == nil || n != 1 {
		t.Fatalf("err=%v n=%d", err, n)
	}
}
