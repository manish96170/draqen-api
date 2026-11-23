package ports

import "errors"

// Kind classifies a port failure so callers branch on it, not on provider messages. The list is closed (see Kinds).
type Kind string

const (
	KindNotFound    Kind = "not_found"   // object, key, secret or KEK does not exist
	KindConflict    Kind = "conflict"    // precondition failed: object exists (IfNoneMatch) or is locked by retention
	KindUnsupported Kind = "unsupported" // a required capability is missing; callers use the documented degradation
	KindInvalid     Kind = "invalid"     // bad argument: caller bug, never retried
	KindDenied      Kind = "denied"      // provider refused the credentials or policy
	KindIntegrity   Kind = "integrity"   // wrap/unwrap failed: wrong AAD, tampered or foreign ciphertext
	KindLimit       Kind = "limit"       // a size, count or connection limit was exceeded
	KindUnavailable Kind = "unavailable" // transient provider failure, retry with backoff
	KindTimeout     Kind = "timeout"     // deadline exceeded, retry with backoff
)

// Kinds returns the closed list in a stable order.
func Kinds() []Kind {
	return []Kind{KindNotFound, KindConflict, KindUnsupported, KindInvalid, KindDenied, KindIntegrity, KindLimit, KindUnavailable, KindTimeout}
}

// Transient reports whether a retry can succeed (portability.md 7.1: transient versus permanent classification).
func (k Kind) Transient() bool { return k == KindUnavailable || k == KindTimeout }

// Sentinels for errors.Is; an *Error matches the sentinel of its Kind.
var (
	ErrNotFound    = &Error{Kind: KindNotFound}
	ErrConflict    = &Error{Kind: KindConflict}
	ErrUnsupported = &Error{Kind: KindUnsupported}
	ErrInvalid     = &Error{Kind: KindInvalid}
	ErrDenied      = &Error{Kind: KindDenied}
	ErrIntegrity   = &Error{Kind: KindIntegrity}
	ErrLimit       = &Error{Kind: KindLimit}
	ErrUnavailable = &Error{Kind: KindUnavailable}
	ErrTimeout     = &Error{Kind: KindTimeout}
)

// Error is the one error type of every port. Error() prints Kind, Port, Op and Detail only. Detail must be a static or structural
// description (a capability name, a field name): never a secret, a key, a plain data key, a provider message or user content.
// Cause is kept for errors.Unwrap and is deliberately not printed, because provider messages can echo credentials.
type Error struct {
	Kind   Kind
	Port   string
	Op     string
	Detail string
	Cause  error
}

func (e *Error) Error() string {
	s := "ports"
	if e.Port != "" {
		s = e.Port
	}
	if e.Op != "" {
		s += "." + e.Op
	}
	s += ": " + string(e.Kind)
	if e.Detail != "" {
		s += " (" + e.Detail + ")"
	}
	return s
}

func (e *Error) Unwrap() error { return e.Cause }

// Is makes errors.Is(err, ports.ErrX) true for any *Error of that Kind.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Port == "" && t.Op == "" && t.Detail == "" && t.Cause == nil && t.Kind == e.Kind
}

// KindOf returns the Kind of the first *Error in the chain, or "" when there is none.
func KindOf(err error) Kind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return ""
}

// Invalid, NotFound and Unsupported are shorthand constructors used by adapters and fakes.
func Invalid(port, op, detail string) error {
	return &Error{Kind: KindInvalid, Port: port, Op: op, Detail: detail}
}

func NotFound(port, op, detail string) error {
	return &Error{Kind: KindNotFound, Port: port, Op: op, Detail: detail}
}

func Unsupported(port, op, detail string) error {
	return &Error{Kind: KindUnsupported, Port: port, Op: op, Detail: detail}
}

// Sanitize returns err as an *Error that prints no provider text: an *Error passes through, anything else becomes KindUnavailable
// with the original kept only as Cause (errors.Is still works, Error() never prints it). nil stays nil.
func Sanitize(port, op string, err error) error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return err
	}
	return &Error{Kind: KindUnavailable, Port: port, Op: op, Cause: err}
}
