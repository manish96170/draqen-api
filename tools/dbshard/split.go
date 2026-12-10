package main

import (
	"bufio"
	"fmt"
	"hash/fnv"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// A package that alone outgrows a shard is split by test: split.txt rows "<package> <parts>". Each part is a unit "package#k"
// that runs the tests whose name hashes to k (go test -run), so a new test lands in a part on its own.

// LoadSplits reads the split.txt rows; blank lines and # lines are skipped.
func LoadSplits(path string) (map[string]int, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- the path is a flag of a developer tool
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for i, line := range strings.Split(string(data), "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		f := strings.Fields(t)
		parts, err := 0, error(nil)
		if len(f) == 2 {
			parts, err = strconv.Atoi(f[1])
		}
		if len(f) != 2 || err != nil || parts < 2 {
			return nil, fmt.Errorf("%s:%d: want \"<package> <parts >= 2>\"", path, i+1)
		}
		out[f[0]] = parts
	}
	return out, nil
}

// PartOf is the part (0-based) a test name belongs to.
func PartOf(test string, parts int) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(test))
	return int(uint64(h.Sum32()) % uint64(parts)) // #nosec G115 -- parts is a small positive count
}

// SplitTests returns, for each part, the tests that belong to it; an empty part is an error (a unit that verifies nothing).
func SplitTests(tests []string, parts int) ([][]string, error) {
	out := make([][]string, parts)
	for _, t := range tests {
		p := PartOf(t, parts)
		out[p] = append(out[p], t)
	}
	for p, s := range out {
		if len(s) == 0 {
			return nil, fmt.Errorf("part %d of %d has no test", p, parts)
		}
		sort.Strings(s)
	}
	return out, nil
}

// RunRegex matches exactly the given top-level tests.
func RunRegex(tests []string) string {
	q := make([]string, len(tests))
	for i, t := range tests {
		q[i] = regexp.QuoteMeta(t)
	}
	return "^(" + strings.Join(q, "|") + ")$"
}

// ListTests asks go test for the top-level tests, examples and fuzz targets of one package under the dbtest tags.
func ListTests(importPath string) ([]string, error) {
	cmd := exec.Command("go", "test", "-tags", "dbtest,eventcat", "-list", ".", importPath) //nolint:gosec // G204: fixed executable, the argument is a package path from go list
	cmd.Env = append(os.Environ(), "DRAQEN_TEST_REQUIRE_DOCKER=0")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go test -list %s: %w", importPath, err)
	}
	var tests []string
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		l := sc.Text()
		if strings.HasPrefix(l, "Test") || strings.HasPrefix(l, "Example") || strings.HasPrefix(l, "Fuzz") {
			tests = append(tests, l)
		}
	}
	return tests, sc.Err()
}
