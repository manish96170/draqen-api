package db

import "context"

type Tx interface {
	Exec(ctx context.Context, sql string, args ...any) (int, error)
}
