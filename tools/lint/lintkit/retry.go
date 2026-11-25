package lintkit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// RetryMissing runs load; if it fails because a file or directory vanished mid-walk (something rewrote the tree concurrently) it
// says so on stderr and runs load once more from scratch. A second failure is returned, so the lint exits 2 instead of passing.
func RetryMissing[T any](what string, load func() (T, error)) (T, error) {
	v, err := load()
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return v, err
	}
	fmt.Fprintf(os.Stderr, "%s: tree changed while loading (%v); retrying once\n", what, err)
	if v, err = load(); err != nil && errors.Is(err, fs.ErrNotExist) {
		err = fmt.Errorf("%s: tree still changing, refusing to pass: %w", what, err)
	}
	return v, err
}
