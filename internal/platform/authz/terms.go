package authz

import "errors"

// ErrNoTxContext is returned when authorization runs outside WithTx/Read: no epoch pair is available, so nothing may be served from cache.
var ErrNoTxContext = errors.New("authz: no transaction context (db.TxInfo), epoch pair unavailable")
