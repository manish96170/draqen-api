package localfs

import (
	"context"
	"errors"
	"io/fs"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func perr(kind ports.Kind, op, detail string) error {
	return &ports.Error{Kind: kind, Port: "objectstore", Op: op, Detail: detail}
}

// mapErr turns a file system or context error into the port's kinds. Path text of *fs.PathError is dropped: only the kind survives.
func mapErr(op string, err error) error {
	var pe *ports.Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &pe):
		return err
	case errors.Is(err, context.Canceled):
		return &ports.Error{Kind: ports.KindTimeout, Port: "objectstore", Op: op, Cause: context.Canceled}
	case errors.Is(err, context.DeadlineExceeded):
		return &ports.Error{Kind: ports.KindTimeout, Port: "objectstore", Op: op, Cause: context.DeadlineExceeded}
	case errors.Is(err, fs.ErrNotExist):
		return ports.NotFound("objectstore", op, "object")
	case errors.Is(err, fs.ErrExist):
		return perr(ports.KindConflict, op, "object exists")
	case errors.Is(err, fs.ErrPermission), strings.Contains(err.Error(), "escapes from parent"):
		return perr(ports.KindDenied, op, "file system refused access")
	}
	return perr(ports.KindUnavailable, op, "file system error")
}

func ctxErr(ctx context.Context, op string) error {
	if err := ctx.Err(); err != nil {
		return mapErr(op, err)
	}
	return nil
}
