package runtimecfg

import (
	"regexp"
	"strings"
)

// Schemes are the secret reference forms (portability.md 6.3); each names the store that resolves it and equals a secrets.provider value.
var Schemes = []string{"env", "file", "ssm", "gcpsm", "ocivault", "vault"}

var envName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,127}$`)

// Denied reports a variable name a runtime must never read: the owner DSN family and every libpq variable. It repeats the rule of the boot
// layer (cmd/internal/boot.Denied, not importable here); a test keeps the two equal.
func Denied(name string) bool {
	return strings.HasPrefix(name, "DB_MIGRATE_DSN") || strings.HasPrefix(name, "PG")
}

// RefScheme returns the scheme of a well-formed reference, or "" and the problem. Values are never echoed.
func RefScheme(path, v string) (string, *Problem) {
	scheme, rest, ok := strings.Cut(v, "://")
	if !ok || !known(scheme) {
		if !ok || strings.Contains(v, "@") || strings.ContainsAny(v, " \t\n") {
			p := errorf(CodeInlineSecret, path, "the value is not a reference and may be a secret or a DSN", "store the secret elsewhere and write a URI such as ssm:///name, file:///path or env://NAME")
			return "", &p
		}
		p := errorf(CodeBadRef, path, "unknown reference scheme", "use one of "+strings.Join(Schemes, ", ")+" followed by ://")
		return "", &p
	}
	bad := func(msg string) (string, *Problem) {
		p := errorf(CodeBadRef, path, msg, "write scheme://location with no credentials, spaces or ..")
		return "", &p
	}
	switch {
	case rest == "" || strings.ContainsAny(rest, " \t\r\n\x00@?#"):
		return bad("the location is empty or holds forbidden characters")
	case scheme == "file" && (!strings.HasPrefix(rest, "/") || hasDotDot(rest)):
		return bad("a file reference must be an absolute path without ..")
	case scheme == "env":
		if !envName.MatchString(rest) {
			return bad("an env reference names one upper-case variable")
		}
		if Denied(rest) {
			p := errorf(CodeOwnerDSN, path, "the owner DSN and libpq variables cannot be referenced", "runtime roles take their DSN from their own reference")
			return "", &p
		}
	}
	return scheme, nil
}

func known(s string) bool {
	for _, k := range Schemes {
		if k == s {
			return true
		}
	}
	return false
}

func hasDotDot(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}
