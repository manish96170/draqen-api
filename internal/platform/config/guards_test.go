package config_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestNewRefusesUnknownAndDuplicateDomains(t *testing.T) {
	if _, err := config.New(config.Deps{Domains: []config.Domain{config.Passive{Name_: "nope"}}}); !errors.Is(err, config.ErrUnknownDomain) {
		t.Errorf("unknown domain: %v", err)
	}
	two := []config.Domain{config.Passive{Name_: "rules"}, config.Passive{Name_: "rules"}}
	if _, err := config.New(config.Deps{Domains: two}); !errors.Is(err, config.ErrUnknownDomain) {
		t.Errorf("duplicate domain: %v", err)
	}
}

func TestEveryCallNeedsTheTransactionContext(t *testing.T) {
	e, _ := config.New(config.Deps{Domains: []config.Domain{config.Passive{Name_: "rules"}}})
	ctx, id, s := context.Background(), uuid.New(), config.Subject{Domain: "rules"}
	var tx db.Tx
	_, e1 := e.Open(ctx, tx, s, id)
	_, e2 := e.Save(ctx, tx, id, []byte(`{}`), 1, id)
	_, e3 := e.Validate(ctx, tx, id)
	_, e4 := e.Publish(ctx, tx, id, "", id)
	e5 := e.Discard(ctx, tx, id, id)
	_, e6 := e.Restore(ctx, tx, s, 1, id)
	_, _, e7 := e.Rebase(ctx, tx, id)
	_, e8 := e.DirectPublish(ctx, tx, s, []byte(`{}`), id)
	e9 := config.Bump(ctx, tx, id, "rules")
	e10 := config.Init(ctx, tx, id)
	_, e11 := config.Prune(ctx, tx)
	for i, err := range []error{e1, e2, e3, e4, e5, e6, e7, e8, e9, e10, e11} {
		if !errors.Is(err, config.ErrNoTxContext) {
			t.Errorf("call %d: %v, want ErrNoTxContext", i+1, err)
		}
	}
}

func TestBumpRefusesAForeignWorkspaceAndAnUnknownKind(t *testing.T) {
	ws := uuid.New()
	ctx := db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws})
	if err := config.Bump(ctx, nil, uuid.New(), "rules"); !errors.Is(err, config.ErrNoTxContext) {
		t.Errorf("foreign workspace: %v", err)
	}
	if err := config.Bump(db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws, Q: nil}), noTx{}, ws, "colour"); !errors.Is(err, config.ErrUnknownEpoch) {
		t.Errorf("unknown kind: %v", err)
	}
}

type noTx struct{ db.Tx }
