package db

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func TestTxInfoRoundTripAndAbsence(t *testing.T) {
	if _, ok := TxInfoFrom(context.Background()); ok {
		t.Fatal("no TxInfo outside a transaction")
	}
	want := TxInfo{Workspace: uuid.New(), User: uuid.New(), Epochs: reqctx.Epochs{Roles: 3, Subject: 7}}
	got, ok := TxInfoFrom(WithTxInfo(context.Background(), want))
	if !ok || got.Epochs != want.Epochs || got.User != want.User {
		t.Fatalf("%+v", got)
	}
}
