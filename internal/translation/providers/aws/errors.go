package aws

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/aws/smithy-go"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

var errBadResponse = fmt.Errorf("%w: %w", providers.ErrTransient, providers.ErrBadResponse)

var codeRe = regexp.MustCompile(`^[A-Za-z]{1,64}$`)

// Error is what the adapter returns for a failed call: the class and the AWS error code (a short fixed identifier),
// never the AWS message, which may repeat request text. Unwrap gives the class for providers.Classify.
type Error struct {
	Class error
	Code  string
}

func (e *Error) Error() string {
	s := "aws translate: " + e.Class.Error()
	if e.Code != "" {
		s += " (" + e.Code + ")"
	}
	return s
}

func (e *Error) Unwrap() error { return e.Class }

var byCode = map[string]error{
	"TooManyRequestsException": providers.ErrTransient, "ThrottlingException": providers.ErrTransient,
	"ServiceUnavailableException": providers.ErrTransient, "InternalServerException": providers.ErrTransient,
	"RequestTimeout":         providers.ErrTransient,
	"LimitExceededException": providers.ErrQuota, "ServiceQuotaExceededException": providers.ErrQuota,
	"AccessDeniedException": providers.ErrAuth, "UnrecognizedClientException": providers.ErrAuth,
	"InvalidSignatureException": providers.ErrAuth, "ExpiredTokenException": providers.ErrAuth,
	"MissingAuthenticationToken": providers.ErrAuth, "NotAuthorized": providers.ErrAuth,
	"UnsupportedLanguagePairException": providers.ErrBadLang, "UnsupportedDisplayLanguageCodeException": providers.ErrBadLang,
	"TextSizeLimitExceededException": providers.ErrTooLarge, "RequestTooLargeException": providers.ErrTooLarge,
	"InvalidRequestException": providers.ErrUnsupported, "InvalidParameterValueException": providers.ErrUnsupported,
	"ResourceNotFoundException": providers.ErrUnsupported, "DetectedLanguageLowConfidenceException": providers.ErrUnsupported,
	"ConflictException": providers.ErrUnsupported, "ConcurrentModificationException": providers.ErrTransient,
}

// mapError turns an SDK error into an *Error, or into context.Canceled when the caller gave up. The SDK message and
// any wrapped transport text are dropped.
func mapError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return fmt.Errorf("aws translate: %w", context.Canceled)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Class: fmt.Errorf("%w: %w", providers.ErrTransient, context.DeadlineExceeded)}
	}
	var api smithy.APIError
	if errors.As(err, &api) {
		code := api.ErrorCode()
		e := &Error{Class: providers.ErrTransient}
		if c, ok := byCode[code]; ok {
			e.Class = c
		}
		if codeRe.MatchString(code) {
			e.Code = code
		}
		return e
	}
	return &Error{Class: providers.ErrTransient}
}
