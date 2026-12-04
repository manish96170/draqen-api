//go:build dbtest

package db_test

import (
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	neonURI = regexp.MustCompile("(?i)postgres(?:ql)?://[^\\s\"'<>\\\\`]+")
	neonKV  = regexp.MustCompile(`(?i)\bhost(?:addr)?\s*=\s*(?:'([^']*)'|([^\s'"]+))`)
)

// syntheticHosts is the only exemption: a fixture file may carry exactly these invented hosts. Any other host in any file, and the
// same hosts in any other path, is a finding.
var syntheticHosts = map[string][]string{
	"internal/platform/db/neon_smoke_redact_test.go":      {"ep-spike-123-pooler.eu-central-1.aws.neon.tech", "ep-spike-123.eu-central-1.aws.neon.tech"},
	"internal/platform/db/neon_scan_cases_dbtest_test.go": {"ep-fake.region.neon.tech", "ep-fake-pooler.example.neon.tech", "ep-fake.neon.tech", "ep-other.eu-central-1.aws.neon.tech", "ep-spike-123.eu-central-1.aws.neon.tech"},
}

func isNeonHost(h string) bool {
	h = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(h), "."))
	return h == "neon.tech" || strings.HasSuffix(h, ".neon.tech")
}

// uriHosts returns the decoded connection hosts of a PostgreSQL URI: the authority hosts and any host/hostaddr query parameters.
func uriHosts(u string) (hosts []string) {
	rest := u[strings.Index(u, "://")+3:]
	query := ""
	if i := strings.Index(rest, "?"); i >= 0 {
		rest, query = rest[:i], rest[i+1:]
	}
	if i := strings.IndexAny(rest, "/#"); i >= 0 {
		rest = rest[:i]
	}
	rest = rest[strings.LastIndex(rest, "@")+1:]
	add := func(list string) {
		for _, h := range strings.Split(list, ",") {
			if i := strings.LastIndex(h, ":"); i >= 0 && !strings.Contains(h[i:], "]") {
				h = h[:i]
			}
			if d, err := url.PathUnescape(h); err == nil {
				h = d
			}
			hosts = append(hosts, h)
		}
	}
	add(rest)
	vals, _ := url.ParseQuery(strings.SplitN(query, "#", 2)[0])
	for _, k := range []string{"host", "hostaddr"} {
		for _, v := range vals[k] {
			add(v)
		}
	}
	return hosts
}

func neonHostsIn(b []byte) (out []string) {
	for _, m := range neonURI.FindAll(b, -1) {
		out = append(out, uriHosts(string(m))...)
	}
	for _, m := range neonKV.FindAllSubmatch(b, -1) {
		out = append(out, string(m[1])+string(m[2]))
	}
	return out
}

func exempt(rel, host string) bool {
	for _, h := range syntheticHosts[filepath.ToSlash(rel)] {
		if strings.EqualFold(h, host) {
			return true
		}
	}
	return false
}

// scanNeonConnStrings walks root and reports every file (test files included) whose PostgreSQL URI or keyword DSN names a Neon host.
// Symlinks are never followed or read, so nothing outside root is inspected; an unreadable directory or file is an error, never clean.
func scanNeonConnStrings(root string) (hits []string, err error) {
	err = filepath.WalkDir(root, func(path string, e fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if e.IsDir() {
			if n := e.Name(); n == ".git" || n == "node_modules" || n == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() {
			return nil
		}
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		rel, _ := filepath.Rel(root, path)
		for _, h := range neonHostsIn(b) {
			if isNeonHost(h) && !exempt(rel, h) {
				hits = append(hits, rel)
				break
			}
		}
		return nil
	})
	return hits, err
}
