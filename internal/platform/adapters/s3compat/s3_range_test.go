package s3compat

import (
	"strconv"
	"strings"
)

// parseRange reads "bytes=a-b" or "bytes=a-" like S3: the end is clamped to the object, a start past the end is not satisfiable.
func parseRange(h string, size int) (a, b int, ok bool) {
	spec, found := strings.CutPrefix(h, "bytes=")
	lo, hi, cut := strings.Cut(spec, "-")
	if !found || !cut {
		return 0, 0, false
	}
	a, err := strconv.Atoi(lo)
	if err != nil || a >= size {
		return 0, 0, false
	}
	b = size - 1
	if hi != "" {
		if e, err := strconv.Atoi(hi); err == nil && e < b {
			b = e
		}
	}
	return a, b, true
}
