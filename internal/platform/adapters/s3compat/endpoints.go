package s3compat

import (
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

// Profile names the endpoint family, which decides addressing, region and capability rules.
type Profile string

const (
	ProfileAWS     Profile = "aws"
	ProfileMinIO   Profile = "minio"
	ProfileFloci   Profile = "floci"
	ProfileR2      Profile = "r2"
	ProfileGCS     Profile = "gcs"
	ProfileOCI     Profile = "oci"
	ProfileGeneric Profile = "generic"
)

var regionRe = regexp.MustCompile(`^[a-z0-9-]{2,32}$`)

// Endpoint is the resolved target of the client.
type Endpoint struct {
	Profile   Profile
	URL       string // "" selects the SDK default AWS endpoint of the region
	Region    string
	PathStyle bool
}

func bad(detail string) error { return ports.Invalid("objectstore", "s3compat", detail) }

// Detect infers the profile from the host: an explicit Config.Profile always wins over it.
func Detect(host string) Profile {
	h := strings.ToLower(host)
	switch {
	case h == "":
		return ProfileAWS
	case strings.HasSuffix(h, ".amazonaws.com") || strings.HasSuffix(h, ".amazonaws.com.cn"):
		return ProfileAWS
	case strings.HasSuffix(h, ".r2.cloudflarestorage.com"):
		return ProfileR2
	case h == "storage.googleapis.com":
		return ProfileGCS
	case strings.Contains(h, ".compat.objectstorage.") && strings.Contains(h, ".oci."):
		return ProfileOCI
	}
	return ProfileGeneric
}

// Resolve applies the endpoint and region rules of the profile. pathStyle only turns path style on: AWS accepts both, the self-hosted and
// OCI/R2 endpoints need it.
func Resolve(c Config) (Endpoint, error) {
	raw := c.Endpoint
	if raw == "" && c.Profile == ProfileOCI && c.Namespace != "" && regionRe.MatchString(c.Region) {
		raw = fmt.Sprintf("https://%s.compat.objectstorage.%s.oci.customer-oci.com", c.Namespace, c.Region)
	}
	host, err := validateEndpoint(raw, c.AllowHTTP, c.AllowLinkLocal)
	if err != nil {
		return Endpoint{}, err
	}
	p := c.Profile
	if p == "" {
		p = Detect(host)
	}
	if _, ok := quirkTable[p]; !ok {
		return Endpoint{}, bad("unknown profile")
	}
	e := Endpoint{Profile: p, URL: raw, Region: c.Region, PathStyle: c.PathStyle || quirkTable[p].PathStyle}
	switch {
	case p == ProfileAWS || p == ProfileOCI:
		if !regionRe.MatchString(e.Region) {
			return Endpoint{}, bad("region is required for this profile")
		}
	case e.Region == "" && (p == ProfileR2 || p == ProfileGCS):
		e.Region = "auto"
	case e.Region == "":
		e.Region = "us-east-1"
	case !regionRe.MatchString(e.Region):
		return Endpoint{}, bad("region")
	}
	if raw == "" && p != ProfileAWS && p != ProfileGCS {
		return Endpoint{}, bad("endpoint is required for this profile")
	}
	if raw == "" && p == ProfileGCS {
		e.URL = "https://storage.googleapis.com"
	}
	return e, nil
}

// validateEndpoint returns the host of a usable endpoint: https (http only with allowHTTP), no credentials, query or path, and no
// link-local or metadata host unless allowLinkLocal. The dial guard (guard.go) repeats the address check at connect time.
func validateEndpoint(raw string, allowHTTP, allowLinkLocal bool) (string, error) {
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", bad("endpoint must be scheme://host[:port] without credentials, path or query")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !allowHTTP) {
		return "", bad("endpoint must be https (plain http needs the explicit dev flag)")
	}
	if !allowLinkLocal && blockedHost(u.Hostname()) {
		return "", bad("endpoint host is link-local or a metadata service")
	}
	return u.Hostname(), nil
}

func blockedHost(h string) bool {
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	if h == "metadata" || h == "metadata.google.internal" || strings.HasSuffix(h, ".internal") && strings.HasPrefix(h, "metadata.") {
		return true
	}
	a, err := netip.ParseAddr(strings.Trim(h, "[]"))
	return err == nil && blockedAddr(a)
}

var metadataAddrs = []netip.Addr{netip.MustParseAddr("fd00:ec2::254"), netip.MustParseAddr("100.100.100.200"), netip.MustParseAddr("168.63.129.16")}

var nat64 = netip.MustParsePrefix("64:ff9b::/96")

// blockedAddr is true for link-local addresses and the known metadata services, also when they are IPv4-mapped or NAT64 mapped.
func blockedAddr(a netip.Addr) bool {
	a = a.Unmap()
	if nat64.Contains(a) {
		b := a.As16()
		return blockedAddr(netip.AddrFrom4([4]byte(b[12:])))
	}
	if a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() {
		return true
	}
	for _, m := range metadataAddrs {
		if a == m {
			return true
		}
	}
	return false
}
