package bedrock

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/aws/smithy-go"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

var errBadResponse = fmt.Errorf("%w: %w", providers.ErrTransient, providers.ErrBadResponse)

var codeRe = regexp.MustCompile(`^[A-Za-z]{1,64}$`)

// Error is what the adapter returns for a failed call: the class and the AWS error code (a short fixed
// identifier), never the AWS message, which may repeat prompt text. Unwrap gives the class for providers.Classify.
type Error struct {
	Class error
	Code  string
}

func (e *Error) Error() string {
	s := "bedrock: " + e.Class.Error()
	if e.Code != "" {
		s += " (" + e.Code + ")"
	}
	return s
}

func (e *Error) Unwrap() error { return e.Class }

var byCode = map[string]error{
	"ThrottlingException": providers.ErrTransient, "ServiceUnavailableException": providers.ErrTransient,
	"InternalServerException": providers.ErrTransient, "ModelTimeoutException": providers.ErrTransient,
	"ModelNotReadyException": providers.ErrTransient, "ModelErrorException": providers.ErrTransient,
	"ModelStreamErrorException":     providers.ErrTransient,
	"ServiceQuotaExceededException": providers.ErrQuota,
	"AccessDeniedException":         providers.ErrAuth, "UnrecognizedClientException": providers.ErrAuth,
	"InvalidSignatureException": providers.ErrAuth, "ExpiredTokenException": providers.ErrAuth,
	"ResourceNotFoundException": providers.ErrUnsupported,
}

// mapError turns an SDK error into an *Error, or into context.Canceled when the caller gave up. The SDK message and
// any wrapped transport text are dropped; the message is only read to recognise an input that is too long.
func mapError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return fmt.Errorf("bedrock: %w", context.Canceled)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Class: fmt.Errorf("%w: %w", providers.ErrTransient, context.DeadlineExceeded)}
	}
	var api smithy.APIError
	if !errors.As(err, &api) {
		return &Error{Class: providers.ErrTransient}
	}
	code := api.ErrorCode()
	e := &Error{Class: providers.ErrTransient}
	if c, ok := byCode[code]; ok {
		e.Class = c
	} else if code == "ValidationException" {
		e.Class = providers.ErrUnsupported
		if m := strings.ToLower(api.ErrorMessage()); strings.Contains(m, "too long") || strings.Contains(m, "too many tokens") {
			e.Class = providers.ErrTooLarge
		}
	}
	if codeRe.MatchString(code) {
		e.Code = code
	}
	return e
}
