package publish_test

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

func TestApplyUnavailableRecomputeFailsClosed(t *testing.T) {
	d, err := publish.NewDomain(publish.DomainDeps{Store: newStore(), SLA: &fakeSLA{}, Recompute: publish.UnavailableRecompute{}, Modes: fakeModes{}, Gates: okGates{}, Entitlements: entFake{true}})
	if err != nil {
		t.Fatal(err)
	}
	em := &recEmitter{}
	if _, err := d.ApplyWith(txCtx(), nil, em, ws, subject(), enc(t, edited())); !errors.Is(err, publish.ErrRecomputeUnavailable) || len(em.got) != 0 {
		t.Fatalf("err %v events %d", err, len(em.got))
	}
	if _, err := d.ApplyWith(txCtx(), nil, &recEmitter{}, ws, subject(), enc(t, baseDoc())); err != nil {
		t.Fatalf("no category change: the unavailable port is never asked: %v", err)
	}
}

func TestUnavailableAdaptersAnswerServiceUnavailable(t *testing.T) {
	for name, err := range map[string]error{"sla": publish.UnavailableSLA{}.ApplyPause(nil, nil, publish.PauseChange{}, ""), "recompute": publish.UnavailableRecompute{}.EnqueueRecompute(nil, nil, [16]byte{}, nil)} {
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != apperr.CodeServiceUnavailable {
			t.Fatalf("%s: %v", name, err)
		}
		if name == "sla" && !errors.Is(err, publish.ErrSLAUnavailable) || name == "recompute" && !errors.Is(err, publish.ErrRecomputeUnavailable) {
			t.Fatalf("%s: sentinel lost", name)
		}
	}
}
