package runtimecfg

import (
	"errors"
	"sort"
	"strings"
)

// ExitConfig is the process exit code of an invalid configuration (EX_CONFIG, portability.md 6.3).
const ExitConfig = 78

// Severity of a Problem: an error stops the start, a warning is printed.
type Severity string

const (
	SevError Severity = "error"
	SevWarn  Severity = "warn"
)

// Error codes. They are stable: tools and docs refer to them.
const (
	CodeFile           = "file_unreadable"
	CodeTooLarge       = "file_too_large"
	CodeSyntax         = "yaml_syntax"
	CodeMultiDoc       = "yaml_multiple_documents"
	CodeUnsafeYAML     = "yaml_unsafe"
	CodeTooDeep        = "yaml_too_deep"
	CodeDuplicateKey   = "duplicate_key"
	CodeUnknownKey     = "unknown_key"
	CodeBadType        = "bad_type"
	CodeUnknownEnv     = "unknown_env"
	CodeBadEnv         = "bad_env_value"
	CodeRequired       = "required"
	CodeBadValue       = "bad_value"
	CodeInlineSecret   = "inline_secret"
	CodeBadRef         = "bad_ref"
	CodeRefScheme      = "ref_scheme_mismatch"
	CodeOwnerDSN       = "owner_dsn_forbidden"
	CodeMatrix         = "matrix_violation"
	CodeWarnLocalKey   = "warn_localfile_key_in_prod"
	CodeWarnNoLock     = "warn_no_object_lock"
	CodeWarnInsecure   = "warn_insecure_transport"
	CodeWarnSMTPListen = "warn_smtp_listener_unsupported"
)

// Problem is one violation with a fix hint. Path is the dotted key (queue.provider); the value is never copied into Msg or Fix.
type Problem struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Path     string   `json:"path"`
	Msg      string   `json:"message"`
	Fix      string   `json:"fix"`
}

func (p Problem) String() string {
	s := string(p.Severity) + " " + p.Code
	if p.Path != "" {
		s += " at " + p.Path
	}
	s += ": " + p.Msg
	if p.Fix != "" {
		s += " (fix: " + p.Fix + ")"
	}
	return s
}

// Error carries every problem of one load; Errors and Warnings split it. Its text lists them all.
type Error struct{ Problems []Problem }

func (e *Error) Error() string {
	lines := make([]string, 0, len(e.Problems))
	for _, p := range e.Problems {
		lines = append(lines, p.String())
	}
	return "runtimecfg: invalid configuration:\n" + strings.Join(lines, "\n")
}

// ExitCode is ExitConfig for every *Error and 1 for anything else; nil is 0.
func ExitCode(err error) int {
	var ce *Error
	switch {
	case err == nil:
		return 0
	case errors.As(err, &ce):
		return ExitConfig
	}
	return 1
}

// Split separates errors from warnings, each sorted by path then code, so output is deterministic.
func Split(ps []Problem) (errs, warns []Problem) {
	sort.SliceStable(ps, func(i, j int) bool {
		if ps[i].Path != ps[j].Path {
			return ps[i].Path < ps[j].Path
		}
		return ps[i].Code < ps[j].Code
	})
	for _, p := range ps {
		if p.Severity == SevWarn {
			warns = append(warns, p)
		} else {
			errs = append(errs, p)
		}
	}
	return errs, warns
}

func errorf(code, path, msg, fix string) Problem {
	return Problem{Code: code, Severity: SevError, Path: path, Msg: msg, Fix: fix}
}

func warnf(code, path, msg, fix string) Problem {
	return Problem{Code: code, Severity: SevWarn, Path: path, Msg: msg, Fix: fix}
}
