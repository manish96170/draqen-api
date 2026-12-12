package boot

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/manish96170/draqen-api/internal/platform/adapters"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/scheduler"
)

// SafeError is an error whose text was written by this repository and holds no value taken from the environment, a database, a secret store or
// an event: it may be logged and sent to the Runtime API as it is. Every other error is described by its class only (Describe).
type SafeError struct {
	Class, Msg string
	Cause      error // kept for errors.Is and errors.As, never printed
}

func (e *SafeError) Error() string { return e.Msg }
func (e *SafeError) Unwrap() error { return e.Cause }

// Failure is what a log line and the Runtime API may carry about an error: a class, a detail that is safe to print, and a correlation id that
// joins the log line to the invocation error.
type Failure struct{ Class, Detail, ID string }

// Describe classifies err. A SafeError and a bootstrap.ConfigError (variable names only, never a value) keep their text; any other error is its
// innermost Go type and a fixed detail, because its text may quote a DSN, a parameter, a payload or a panic value.
func Describe(err error) Failure {
	f := Failure{ID: correlationID()}
	var se *SafeError
	var ce *bootstrap.ConfigError
	switch {
	case errors.As(err, &se):
		f.Class, f.Detail = se.Class, se.Msg
	case errors.As(err, &ce):
		f.Class, f.Detail = "config", ce.Error()
	case knownDetail(err) != "":
		f.Class, f.Detail = "known", knownDetail(err)
	default:
		f.Class, f.Detail = rootType(err), "details withheld"
	}
	return f
}

func rootType(err error) string {
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return fmt.Sprintf("%T", err)
		}
		err = next
	}
}

func correlationID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// known are sentinel errors with a fixed text written in this repository. Only the sentinel's own text is printed, never the text of the error
// that wraps it, because the wrapper may quote a tick name or an id taken from the event.
func known() []error {
	return []error{scheduler.ErrUnknownTick, scheduler.ErrBadTick, scheduler.ErrBadDue, scheduler.ErrNotBound, scheduler.ErrNoTicks,
		scheduler.ErrLeaderBusy, scheduler.ErrBusy, scheduler.ErrTickTimeout, scheduler.ErrNoTx, adapters.ErrBadTickEvent, adapters.ErrTickFailed, adapters.ErrSQSConfig}
}

func knownDetail(err error) string {
	for _, k := range known() {
		if errors.Is(err, k) {
			return k.Error()
		}
	}
	return ""
}
