package migrate

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/runtimecfg"
)

// maxSecretFile caps a file: reference (a password and its newline, not a document).
const maxSecretFile = 4096

var envRefName = regexp.MustCompile(`^(DRAQEN|DQ)_[A-Z0-9_]{1,100}$`)

// envRefAllowed: an env: reference may name only a DRAQEN_ or DQ_ variable that is not in the denied family of runtimecfg.Denied (PG* and
// DB_MIGRATE_DSN*) or AWS_*. Without this a reference could read a credential the process holds for another purpose.
func envRefAllowed(name string) bool {
	return envRefName.MatchString(name) && !runtimecfg.Denied(name) && !strings.HasPrefix(name, "AWS_")
}

// refAllowed applies the env: rule to a reference of any scheme (other schemes pass).
func refAllowed(ref string) bool {
	scheme, name, _ := strings.Cut(ref, ":")
	return scheme != "env" || envRefAllowed(name)
}

// readSecretFile reads a secret file that is not a symlink, is a regular file of mode 0400 or 0600 and at most maxSecretFile bytes. The checked
// file is the opened one (Lstat, open, SameFile), so a swap between the check and the read is refused.
func readSecretFile(path string) (string, error) {
	path = filepath.Clean(path)
	li, err := os.Lstat(path)
	if err != nil || !li.Mode().IsRegular() || li.Mode().Perm()&^0o600 != 0 || li.Size() > maxSecretFile {
		return "", errors.New("unresolved")
	}
	f, err := os.Open(path) //nolint:gosec // path is a cleaned reference, checked above
	if err != nil {
		return "", errors.New("unresolved")
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil || !os.SameFile(li, fi) || fi.Size() > maxSecretFile {
		return "", errors.New("unresolved")
	}
	b, err := io.ReadAll(io.LimitReader(f, maxSecretFile+1))
	if err != nil || len(b) == 0 || len(b) > maxSecretFile {
		return "", errors.New("unresolved")
	}
	return strings.TrimRight(string(b), "\r\n"), nil
}

// DefaultResolver resolves env:NAME (see envRefAllowed) and file:PATH (see readSecretFile). A reference of any other scheme is refused: a Secrets
// Manager reference needs the resolver of the Lambda profile. Failures carry no text from the reference or the secret.
func DefaultResolver(getenv func(string) string) Resolver {
	return func(_ context.Context, ref string) (string, error) {
		scheme, name, _ := strings.Cut(ref, ":")
		switch {
		case scheme == "env" && envRefAllowed(name):
			if v := getenv(name); v != "" {
				return v, nil
			}
		case scheme == "file":
			return readSecretFile(name)
		}
		return "", errors.New("unresolved")
	}
}

// ParseRefs reads "role=scheme:name,role=scheme:name" (the DRAQEN_ROLE_SECRET_REFS variable). Only references are accepted, so an error never
// quotes the input: a value that is not a reference might be a password.
func ParseRefs(s string) (map[string]string, error) {
	out := map[string]string{}
	if strings.TrimSpace(s) == "" {
		return out, nil
	}
	for _, kv := range strings.Split(s, ",") {
		role, ref, ok := strings.Cut(strings.TrimSpace(kv), "=")
		if !ok || !isLoginRole(role) || !refPattern.MatchString(ref) || !refAllowed(ref) {
			return nil, rolesErr("params", "DRAQEN_ROLE_SECRET_REFS must be login_role=scheme:name pairs", nil)
		}
		if _, dup := out[role]; dup {
			return nil, rolesErr("params", "DRAQEN_ROLE_SECRET_REFS names role "+role+" twice", nil)
		}
		out[role] = ref
	}
	return out, nil
}
