package migrate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// DefaultResolver resolves env:NAME (the value of an environment variable, through getenv) and file:PATH (a file without its trailing newline). A
// reference of any other scheme is refused: a Secrets Manager reference needs the resolver of the Lambda profile.
func DefaultResolver(getenv func(string) string) Resolver {
	return func(_ context.Context, ref string) (string, error) {
		scheme, name, _ := strings.Cut(ref, ":")
		switch scheme {
		case "env":
			if v := getenv(name); v != "" {
				return v, nil
			}
		case "file":
			if b, err := os.ReadFile(filepath.Clean(name)); err == nil && len(b) > 0 {
				return strings.TrimRight(string(b), "\r\n"), nil
			}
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
		if !ok || !isLoginRole(role) || !refPattern.MatchString(ref) {
			return nil, rolesErr("params", "DRAQEN_ROLE_SECRET_REFS must be login_role=scheme:name pairs", nil)
		}
		if _, dup := out[role]; dup {
			return nil, rolesErr("params", "DRAQEN_ROLE_SECRET_REFS names role "+role+" twice", nil)
		}
		out[role] = ref
	}
	return out, nil
}
