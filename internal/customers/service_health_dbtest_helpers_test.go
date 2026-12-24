//go:build dbtest

package customers_test

import "errors"

func asAppErr[T any](err error, out *T) bool { return errors.As(err, out) }

func isErr(err, target error) bool { return errors.Is(err, target) }
