package awssdk

import (
	"context"
	"errors"
	"net/http"

	"github.com/aws/smithy-go"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

// mapErr turns an SDK error into the port's error kinds. Only the API error code (a fixed protocol token) reaches Detail; the provider
// message, which can echo a key, a bucket or a header, never does. The cause is kept only for context errors, so errors.Is(err,
// context.Canceled) holds without keeping provider text reachable through Unwrap.
func mapErr(op string, err error) error {
	if err == nil {
		return nil
	}
	var pe *ports.Error
	if errors.As(err, &pe) {
		return err
	}
	e := &ports.Error{Port: "objectstore", Op: op}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		e.Kind, e.Cause = ports.KindTimeout, ctxCause(err)
		return e
	}
	code := ""
	var ae smithy.APIError
	if errors.As(err, &ae) {
		code = ae.ErrorCode()
		e.Detail = code
	}
	e.Kind = kindOf(code, statusOf(err))
	return e
}

func ctxCause(err error) error {
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	return context.DeadlineExceeded
}

func statusOf(err error) int {
	var hs interface{ HTTPStatusCode() int }
	if errors.As(err, &hs) {
		return hs.HTTPStatusCode()
	}
	return 0
}

// kindOf classifies by code first (HEAD answers carry a status only) and then by status. Unknown 4xx are permanent, everything else
// (5xx, transport failures, throttling) is transient.
func kindOf(code string, status int) ports.Kind {
	switch code {
	case "NoSuchKey", "NoSuchVersion", "NotFound":
		return ports.KindNotFound
	case "PreconditionFailed", "ObjectLockedException":
		return ports.KindConflict
	case "AccessDenied", "InvalidAccessKeyId", "SignatureDoesNotMatch", "ExpiredToken", "InvalidToken", "AllAccessDisabled":
		return ports.KindDenied
	case "EntityTooLarge":
		return ports.KindLimit
	case "NoSuchBucket", "InvalidRange", "InvalidArgument", "InvalidRequest", "InvalidBucketName", "MalformedXML", "NotImplemented":
		return ports.KindInvalid
	case "SlowDown", "ServiceUnavailable", "InternalError", "RequestTimeout", "ConditionalRequestConflict", "OperationAborted":
		return ports.KindUnavailable
	}
	switch {
	case status == http.StatusNotFound:
		return ports.KindNotFound
	case status == http.StatusPreconditionFailed:
		return ports.KindConflict
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return ports.KindDenied
	case status == http.StatusRequestedRangeNotSatisfiable || status == http.StatusBadRequest:
		return ports.KindInvalid
	case status == http.StatusRequestEntityTooLarge:
		return ports.KindLimit
	case status >= 400 && status < 500 && status != http.StatusTooManyRequests && status != http.StatusRequestTimeout:
		return ports.KindInvalid
	}
	return ports.KindUnavailable
}
