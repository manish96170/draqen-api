package main

import (
	"bytes"
	"fmt"
	"go/build"
	"go/build/constraint"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

const maxTags = 6

var knownOS = map[string]bool{"aix": true, "android": true, "darwin": true, "dragonfly": true, "freebsd": true, "hurd": true, "illumos": true,
	"ios": true, "js": true, "linux": true, "nacl": true, "netbsd": true, "openbsd": true, "plan9": true, "solaris": true, "wasip1": true, "windows": true}

var releaseRE = regexp.MustCompile(`^go1\.\d+$`)

// builtinTag: a tag the go command sets itself (a platform, an architecture or a toolchain), not a tag the repository defines.
func builtinTag(t string) bool {
	switch t {
	case "unix", "cgo", "gc", "gccgo", "386", "amd64", "arm", "arm64", "loong64", "mips", "mips64", "mips64le", "mipsle", "ppc64", "ppc64le", "riscv64", "s390x", "wasm":
		return true
	}
	return knownOS[t] || releaseRE.MatchString(t)
}

func constraintTags(e constraint.Expr, into map[string]bool) {
	switch x := e.(type) {
	case *constraint.TagExpr:
		into[x.Tag] = true
	case *constraint.NotExpr:
		constraintTags(x.X, into)
	case *constraint.AndExpr:
		constraintTags(x.X, into)
		constraintTags(x.Y, into)
	case *constraint.OrExpr:
		constraintTags(x.X, into)
		constraintTags(x.Y, into)
	}
}

// config is one build configuration: a GOOS and the set of repository-defined tags that are on.
type config struct {
	goos string
	tags []string
}

// name identifies the configuration in reports and in the allow file: the tags that are on, with the platform when it is not the host's.
func (c config) name() string {
	n := strings.Join(c.tags, "+")
	if n == "" {
		n = "default"
	}
	if c.goos != runtime.GOOS {
		n = c.goos + ":" + n
	}
	return n
}

func (c config) String() string { return c.goos + "+" + strings.Join(c.tags, ",") }

// configs enumerates every combination of the tags and platforms the sources mention: all subsets of the repository's own tags on the
// host platform and on every other platform a file name or constraint names. More than maxTags tags is an error, not a sample.
func (src *source) configs() ([]config, error) {
	custom, oses := map[string]bool{}, map[string]bool{runtime.GOOS: true}
	for _, rel := range src.rels {
		b, err := os.ReadFile(filepath.Clean(filepath.Join(src.root, rel)))
		if err != nil {
			return nil, err
		}
		tags := map[string]bool{}
		for _, line := range strings.Split(string(headerOf(b)), "\n") {
			if constraint.IsGoBuild(line) {
				if e, err := constraint.Parse(line); err == nil {
					constraintTags(e, tags)
				} else {
					return nil, fmt.Errorf("%s: bad build constraint: %v", rel, err)
				}
			}
		}
		parts := strings.Split(strings.TrimSuffix(filepath.Base(rel), ".go"), "_")
		for _, p := range parts[1:] {
			if knownOS[p] {
				oses[p] = true
			}
		}
		for t := range tags {
			if knownOS[t] {
				oses[t] = true
			} else if !builtinTag(t) {
				custom[t] = true
			}
		}
	}
	if len(custom) > maxTags {
		return nil, fmt.Errorf("%d build tags in use, more than the %d the lint combines: refusing to sample", len(custom), maxTags)
	}
	var names, osl []string
	for t := range custom {
		names = append(names, t)
	}
	for o := range oses {
		osl = append(osl, o)
	}
	sort.Strings(names)
	sort.Strings(osl)
	var out []config
	for _, o := range osl {
		for m := 0; m < 1<<len(names); m++ {
			c := config{goos: o}
			for i, n := range names {
				if m&(1<<i) != 0 {
					c.tags = append(c.tags, n)
				}
			}
			out = append(out, c)
		}
	}
	return out, nil
}

// headerOf returns the comment block before the package clause.
func headerOf(b []byte) []byte {
	if i := bytes.Index(b, []byte("\npackage ")); i >= 0 {
		return b[:i]
	}
	return b
}

// selected lists the files that the go command would compile in configuration c.
func (src *source) selected(c config) ([]string, error) {
	ctx := build.Default
	ctx.GOOS, ctx.BuildTags = c.goos, c.tags
	var out []string
	for _, rel := range src.rels {
		ok, err := ctx.MatchFile(filepath.Join(src.root, filepath.Dir(rel)), filepath.Base(rel))
		if err != nil {
			return nil, fmt.Errorf("%s: %v", rel, err)
		}
		if ok {
			out = append(out, rel)
		}
	}
	return out, nil
}
