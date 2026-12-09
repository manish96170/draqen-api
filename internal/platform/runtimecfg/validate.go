package runtimecfg

import (
	"fmt"
	"net/netip"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

// patterns holds the compiled pattern tag of every key, built once at start-up.
var patterns = compilePatterns(reflect.TypeOf(Config{}), map[string]*regexp.Regexp{})

func compilePatterns(t reflect.Type, m map[string]*regexp.Regexp) map[string]*regexp.Regexp {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Type.Kind() == reflect.Struct {
			compilePatterns(f.Type, m)
		} else if p := f.Tag.Get("pattern"); p != "" {
			m[p] = regexp.MustCompile(p)
		}
	}
	return m
}

func pattern(s string) *regexp.Regexp { return patterns[s] }

// Validate checks c, which Defaults has filled: the tags of Config (required, enum, bounds, pattern, references), then the matrix of
// portability.md 3.12 and the cross rules. It returns every problem at once, errors and warnings, never a value.
func Validate(c *Config) []Problem {
	var out []Problem
	walkTags(reflect.ValueOf(*c), "", &out)
	out = append(out, secretURLs(c)...)
	out = append(out, checkEdge(c)...)
	return append(out, checkMatrix(c)...)
}

func walkTags(v reflect.Value, path string, out *[]Problem) {
	for i := 0; i < v.NumField(); i++ {
		sf, f := v.Type().Field(i), v.Field(i)
		p := join(path, sf.Tag.Get("yaml"))
		if f.Kind() == reflect.Struct {
			walkTags(f, p, out)
			continue
		}
		if sf.Tag.Get("req") == "1" && f.IsZero() {
			*out = append(*out, errorf(CodeRequired, p, "a value is required", "set "+p))
		}
		if !f.IsZero() {
			*out = append(*out, checkLeaf(sf, f, p)...)
		}
	}
}

func checkLeaf(sf reflect.StructField, f reflect.Value, p string) []Problem {
	bad := func(msg, fix string) []Problem { return []Problem{errorf(CodeBadValue, p, msg, fix)} }
	if sf.Tag.Get("ref") == "1" {
		_, prob := RefScheme(p, f.String())
		if prob != nil {
			return []Problem{*prob}
		}
		return nil
	}
	if e := sf.Tag.Get("enum"); e != "" {
		if s := fmt.Sprint(f.Interface()); !contains(strings.Split(e, ","), s) {
			return bad("not an allowed value", "use one of "+strings.ReplaceAll(e, ",", ", "))
		}
	}
	switch f.Kind() {
	case reflect.Int:
		if prob := intProblem(sf, p, int(f.Int())); prob != nil {
			return []Problem{*prob}
		}
	case reflect.String:
		if pt := sf.Tag.Get("pattern"); pt != "" && !pattern(pt).MatchString(f.String()) && !strings.Contains(authority(f.String()), "@") {
			return bad("has an invalid form", "see contract/draqen-config.schema.json for the pattern")
		}
	}
	return nil
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// secretURLs flags credentials written into a URL (user:password@host) in the plain URL fields.
func secretURLs(c *Config) []Problem {
	var out []Problem
	for _, u := range [][2]string{{"public_base_url", c.PublicBaseURL}, {"objects.endpoint", c.Objects.Endpoint}, {"queue.url_prefix", c.Queue.URLPrefix}} {
		if strings.Contains(authority(u[1]), "@") {
			out = append(out, errorf(CodeInlineSecret, u[0], "credentials inside a URL are not allowed", "remove user:password@ and use a *_ref field"))
		}
	}
	return out
}

func authority(u string) string {
	_, rest, ok := strings.Cut(u, "://")
	if !ok {
		return ""
	}
	a, _, _ := strings.Cut(rest, "/")
	return a
}

func checkEdge(c *Config) []Problem {
	var out []Problem
	for i, cidr := range c.Edge.TrustedProxies {
		if _, err := netip.ParsePrefix(cidr); err != nil {
			out = append(out, errorf(CodeBadValue, fmt.Sprintf("edge.trusted_proxies[%d]", i), "not a CIDR", "write an address with a prefix length, for example 10.0.0.0/8"))
		}
	}
	if len(c.Edge.TrustedProxies) > 32 {
		out = append(out, errorf(CodeBadValue, "edge.trusted_proxies", "more than 32 entries", "aggregate the ranges"))
	}
	return out
}

// intProblem checks n against the min and max tags; an explicit 0 below the minimum is a problem, not "unset".
func intProblem(sf reflect.StructField, path string, n int) *Problem {
	lo, _ := strconv.Atoi(sf.Tag.Get("min"))
	hi, _ := strconv.Atoi(sf.Tag.Get("max"))
	if n >= lo && (hi == 0 || n <= hi) {
		return nil
	}
	p := errorf(CodeBadValue, path, fmt.Sprintf("outside %d..%d", lo, hi), "pick a value inside the range")
	return &p
}
