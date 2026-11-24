package db

import (
	"bufio"
	"errors"
	"net/url"
	"os"
	"regexp"
	"strings"
)

// smokeEnv is everything the opt-in Neon smoke reads from the process environment. Nothing in this file prints or wraps a value:
// every refusal is a fixed sentence, so a mistaken environment cannot leak itself through the guard.
type smokeEnv struct {
	Enabled, SpikesOK, Branch, Endpoint string
	Pooled, Direct                      string
	Allow                               []string // reviewed endpoint ids (deploy/neon/spikes_endpoints.txt)
}

var errSkip = errors.New("not opted in")

var endpointRE = regexp.MustCompile(`^ep-[a-z0-9]+(-[a-z0-9]+)*$`)

func prodLooking(s string) bool {
	s = strings.ToLower(s)
	for _, w := range []string{"prod", "live", "main", "master", "primary", "customer"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func loadAllow(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	for sc := bufio.NewScanner(f); sc.Scan(); {
		if l := strings.TrimSpace(sc.Text()); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

// check returns errSkip when the smoke is not enabled, and a fixed-text refusal when it is enabled against anything that is not the
// reviewed spikes target. Neon does not expose the branch name in the URL, so NEON_BRANCH=spikes is a declaration, not proof: the proof
// is the reviewed endpoint allow-list plus the host, domain, database and TLS checks below.
func (e smokeEnv) check() error {
	if e.Enabled != "1" {
		return errSkip
	}
	if e.SpikesOK != "1" || e.Branch != "spikes" {
		return errors.New("refused: DRAQEN_SPIKES_OK=1 and NEON_BRANCH=spikes are both required")
	}
	if !endpointRE.MatchString(e.Endpoint) || prodLooking(e.Endpoint) {
		return errors.New("refused: DRAQEN_NEON_SMOKE_ENDPOINT is not a spikes-looking endpoint id")
	}
	listed := false
	for _, a := range e.Allow {
		listed = listed || a == e.Endpoint
	}
	if !listed {
		return errors.New("refused: the endpoint is not in deploy/neon/spikes_endpoints.txt (owner review required)")
	}
	p, perr := url.Parse(e.Pooled)
	d, derr := url.Parse(e.Direct)
	if perr != nil || derr != nil || p.Hostname() == "" || d.Hostname() == "" {
		return errors.New("refused: DATABASE_URL or DATABASE_URL_UNPOOLED is not a usable connection string")
	}
	rest, ok := strings.CutPrefix(p.Hostname(), e.Endpoint+"-pooler.")
	drest, dok := strings.CutPrefix(d.Hostname(), e.Endpoint+".")
	if !ok || !dok || rest != drest || !strings.HasSuffix(rest, ".neon.tech") {
		return errors.New("refused: both hosts must be the allow-listed endpoint (pooled and direct) on the same neon.tech domain")
	}
	db := strings.Trim(p.Path, "/")
	if db == "" || p.Path != d.Path || prodLooking(db) || prodLooking(p.Hostname()) {
		return errors.New("refused: the two URLs must name the same database, and it must not look like production")
	}
	for _, u := range []*url.URL{p, d} {
		if u.User == nil || u.User.Username() == "" {
			return errors.New("refused: connection string without a user")
		}
		if m := u.Query().Get("sslmode"); m != "require" && m != "verify-full" && m != "verify-ca" {
			return errors.New("refused: sslmode must be require, verify-ca or verify-full")
		}
	}
	return nil
}
