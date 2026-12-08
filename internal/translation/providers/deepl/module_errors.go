package deepl

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/integrations/safehttp"
	"github.com/manish96170/draqen-api/internal/translation/providers"
)

var errBadResponse = fmt.Errorf("%w: %w", providers.ErrTransient, providers.ErrBadResponse)

// StatusQuotaExceeded is the DeepL status for an exhausted character quota. It is permanent until the quota resets
// (providers.ErrQuota, class ClassQuota), unlike 429 which is transient.
const StatusQuotaExceeded = 456

const maxRetryAfter = time.Hour

// Error is what the adapter returns for a failed call. It carries the class, the HTTP status and the Retry-After
// the server asked for, never a response body or request text. Unwrap gives the class for providers.Classify.
type Error struct {
	Class      error
	Status     int
	RetryAfter time.Duration
}

func (e *Error) Error() string {
	s := "deepl: " + e.Class.Error()
	if e.Status > 0 {
		s += " (http " + strconv.Itoa(e.Status) + ")"
	}
	return s
}

func (e *Error) Unwrap() error { return e.Class }

// statusError maps a non-2xx status. snippet is a bounded prefix of the body, read only to tell apart the 400 causes;
// it is not copied into the error.
func statusError(status int, h http.Header, snippet []byte, now time.Time) *Error {
	e := &Error{Status: status}
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		e.Class = providers.ErrAuth
	case status == StatusQuotaExceeded:
		e.Class = providers.ErrQuota
	case status == http.StatusRequestEntityTooLarge || status == http.StatusRequestURITooLong:
		e.Class = providers.ErrTooLarge
	case status == http.StatusBadRequest:
		e.Class = badRequestClass(strings.ToLower(string(snippet)))
	case status == http.StatusTooManyRequests || status >= 500:
		e.Class, e.RetryAfter = providers.ErrTransient, parseRetryAfter(h.Get("Retry-After"), now)
	case status >= 300 && status < 400:
		e.Class = errBadResponse
	default:
		e.Class = providers.ErrUnsupported
	}
	return e
}

func badRequestClass(body string) error {
	switch {
	case strings.Contains(body, "_lang") && strings.Contains(body, "not supported"):
		return providers.ErrBadLang
	}
	return providers.ErrUnsupported
}

func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if s, err := strconv.ParseUint(v, 10, 31); err == nil {
		return min(time.Duration(s)*time.Second, maxRetryAfter)
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(0, min(t.Sub(now), maxRetryAfter))
	}
	return 0
}

// transportError maps a failure of Doer.Do. The text of err is dropped: it may hold the URL or a peer address.
func (a *Adapter) transportError(ctx context.Context, err error) error {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return fmt.Errorf("deepl: %w", context.Canceled)
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return &Error{Class: fmt.Errorf("%w: %w", providers.ErrTransient, context.DeadlineExceeded)}
	case errors.Is(err, safehttp.ErrHostBlocked), errors.Is(err, safehttp.ErrTLSFailed):
		return &Error{Class: providers.ErrUnsupported}
	case errors.Is(err, safehttp.ErrResponseTooLarge):
		return &Error{Class: errBadResponse}
	}
	e := &Error{Class: providers.ErrTransient}
	var ra *safehttp.RetryAfterError
	if errors.As(err, &ra) {
		e.RetryAfter = max(0, min(ra.Until.Sub(a.clk.Now()), maxRetryAfter))
	}
	return e
}
