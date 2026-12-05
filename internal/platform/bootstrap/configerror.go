package bootstrap

import (
	"fmt"
	"sort"
	"strings"
)

// ConfigError lists every missing and every invalid variable at once, never a value.
type ConfigError struct{ Missing, Invalid []string }

func (e *ConfigError) Error() string {
	var parts []string
	if len(e.Missing) > 0 {
		parts = append(parts, "missing: "+strings.Join(e.Missing, ", "))
	}
	if len(e.Invalid) > 0 {
		parts = append(parts, "invalid: "+strings.Join(e.Invalid, "; "))
	}
	return "bootstrap: configuration " + strings.Join(parts, "; ")
}

func (e *ConfigError) bad(format string, a ...any) {
	e.Invalid = append(e.Invalid, fmt.Sprintf(format, a...))
}
func (e *ConfigError) miss(names string) { e.Missing = append(e.Missing, names) }
func (e *ConfigError) err() error {
	if len(e.Missing)+len(e.Invalid) == 0 {
		return nil
	}
	sort.Strings(e.Missing)
	return e
}
