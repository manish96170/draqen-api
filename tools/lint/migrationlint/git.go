package main

import (
	"bytes"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

func git(root string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...) //nolint:gosec // fixed git subcommands, base ref validated
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// gitFindings applies the merged-file rules against base: a file that exists on base must not be modified, removed or
// retyped, and a new file must have a version above every file of its module on base (ci-cd section 7).
func gitFindings(root, base string) ([]finding, error) {
	if base == "" || strings.HasPrefix(base, "-") {
		return nil, fmt.Errorf("invalid -base %q", base)
	}
	diff, err := git(root, "diff", "--relative", "--name-status", "--no-renames", base, "--", "db/migrations")
	if err != nil {
		return nil, err
	}
	untracked, err := git(root, "ls-files", "--others", "--exclude-standard", "--", "db/migrations")
	if err != nil {
		return nil, err
	}
	tree, err := git(root, "ls-tree", "-r", "--name-only", base, "--", "db/migrations")
	if err != nil {
		return nil, err
	}
	latest := map[string]int64{}
	for _, p := range strings.Fields(tree) {
		if m, v, ok := parsePath(p); ok && v > latest[m] {
			latest[m] = v
		}
	}
	var out []finding
	added := map[string]bool{}
	for _, p := range strings.Fields(untracked) {
		added[p] = true
	}
	for _, l := range strings.Split(strings.TrimSpace(diff), "\n") {
		st, p, ok := strings.Cut(l, "\t")
		switch {
		case !ok || !strings.HasSuffix(p, ".sql"):
		case st == "A":
			added[p] = true
		case st == "D":
			out = append(out, finding{p, 1, "merged-file-removed", "a file already on " + base + " must not be removed"})
		default:
			out = append(out, finding{p, 1, "merged-file-edited", "a file already on " + base + " must not be edited (status " + st + ")"})
		}
	}
	for p := range added {
		if m, v, ok := parsePath(p); ok && v <= latest[m] {
			out = append(out, finding{p, 1, "timestamp-order", fmt.Sprintf("version must be greater than %d, the newest of module %s on %s", latest[m], m, base)})
		}
	}
	return out, nil
}

// parsePath splits db/migrations/<module>/<version>_<name>.sql.
func parsePath(p string) (module string, version int64, ok bool) {
	parts := strings.Split(p, "/")
	if len(parts) != 4 || !strings.HasSuffix(p, ".sql") {
		return "", 0, false
	}
	v, _, _ := strings.Cut(parts[3], "_")
	n, err := strconv.ParseInt(v, 10, 64)
	return parts[2], n, err == nil
}
