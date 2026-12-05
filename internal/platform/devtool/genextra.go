package devtool

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// goEnv keeps `go run` from editing go.mod or go.sum. Offline works too: with GOPROXY=off the generators run when the modules are already in
// the module cache; a cold cache needs the network once (go mod download).
func goEnv() []string { return []string{"GOFLAGS=-mod=readonly"} }

// extraGenerated lists files under the generated-output directory (internal/gen, or outDir) that no generator produces but that look
// generated: a name ending in _gen.go or a "Code generated" header. A leftover from a removed generator or a hand-made file would otherwise
// compile into the binary and pass --check.
func (e Env) extraGenerated(outDir string) ([]string, error) {
	base, flat := filepath.Join(e.Root, "internal", "gen"), false
	if outDir != "" {
		base, flat = outDir, true
	}
	want := []string{}
	for _, g := range generators() {
		for _, o := range append([]string{g.out}, g.more...) {
			if flat {
				o = filepath.Base(o)
			} else {
				o, _ = filepath.Rel("internal/gen", o)
			}
			want = append(want, filepath.ToSlash(o))
		}
	}
	var extra []string
	err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		rel, _ := filepath.Rel(base, p)
		rel = filepath.ToSlash(rel)
		if slices.Contains(want, rel) {
			return nil
		}
		if strings.HasSuffix(p, "_gen.go") || hasGeneratedHeader(p) {
			extra = append(extra, "unexpected generated file "+rel)
		}
		return nil
	})
	if os.IsNotExist(err) {
		return nil, nil
	}
	return extra, err
}

func hasGeneratedHeader(p string) bool {
	f, err := os.Open(p) //nolint:gosec // path comes from walking the generated-output directory
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	b := make([]byte, 2048)
	n, _ := f.Read(b)
	return strings.Contains(string(b[:n]), "Code generated")
}
