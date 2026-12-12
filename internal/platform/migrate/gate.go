package migrate

import (
	"fmt"
	"strconv"
	"strings"
)

// ParseSemver parses MAJOR.MINOR.PATCH (digits only; no prefix, pre-release or build part).
func ParseSemver(s string) ([3]int, error) {
	var v [3]int
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, fmt.Errorf("migrate: %q is not MAJOR.MINOR.PATCH", s)
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || p != strconv.Itoa(n) {
			return v, fmt.Errorf("migrate: %q is not MAJOR.MINOR.PATCH", s)
		}
		v[i] = n
	}
	return v, nil
}

func semverLess(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// CheckGate decides whether contract file f may run (F00 RULE-21): every expand file it depends on must be applied and
// introduced by a release strictly older than minCompat, the min_compatible_release of the target release.
func CheckGate(f File, applied []Record, minCompat string) error {
	_, err := gateCheck(f, applied, minCompat)
	return err
}

// gateCheck is CheckGate with the fixed code of the first reason (empty when the file may run).
func gateCheck(f File, applied []Record, minCompat string) (string, error) {
	if f.Phase != Contract || len(f.Depends) == 0 {
		return CodeContractBlocked, fmt.Errorf("%w: %s@%d is not a contract file with dependencies", ErrGate, f.Module, f.Version)
	}
	min, err := ParseSemver(minCompat)
	if err != nil {
		return GateReleaseInvalid, fmt.Errorf("%w: min_compatible_release: %v", ErrGate, err)
	}
	by := map[Dep]Record{}
	for _, r := range applied {
		by[Dep{r.Module, r.Version}] = r
	}
	for _, d := range f.Depends {
		r, ok := by[d]
		if !ok || r.Phase != Expand {
			return GateExpandNotApplied, fmt.Errorf("%w: %s@%d needs applied expand file %s@%d", ErrGate, f.Module, f.Version, d.Module, d.Version)
		}
		rel, err := ParseSemver(r.Release)
		if err != nil || !semverLess(rel, min) {
			return GateExpandTooRecent, fmt.Errorf("%w: %s@%d: expand %s@%d came with release %s, min_compatible_release is %s", ErrGate, f.Module, f.Version, d.Module, d.Version, r.Release, minCompat)
		}
	}
	return "", nil
}
