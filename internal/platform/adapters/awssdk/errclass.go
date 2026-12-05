package awssdk

import (
	"context"
	"errors"

	"github.com/aws/smithy-go"
)

// errClass names an SDK error by its API error code (or its kind) and never by its message, which may echo a parameter name or value.
func errClass(err error) string {
	var ae smithy.APIError
	switch {
	case errors.As(err, &ae):
		return ae.ErrorCode()
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	}
	return "transport or configuration error"
}
