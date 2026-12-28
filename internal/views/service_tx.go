package views

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

type unavailableTx struct{}

func (unavailableTx) InTx(context.Context, reqctx.Actor, func(context.Context, db.Tx, events.Emitter) error) error {
	return ErrBadDeps
}
