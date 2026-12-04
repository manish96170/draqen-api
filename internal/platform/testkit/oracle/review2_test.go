package oracle

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Continuation of review_test.go (150-line limit).

func TestSensitiveTextNeverReported(t *testing.T) { // U57-08
	const secret = "SECRET-TITLE"
	fs := CompareObservations("e", Observation{Order: []string{secret}}, Observation{Order: []string{"x"}})
	if len(fs) != 1 || strings.Contains(fs[0].Detail, secret) {
		t.Fatalf("%v", fs)
	}
	s := newSt()
	f := s.fixture()
	f.Hide = func(context.Context, string) error { return errors.New(secret) }
	rep := run1(t, doStatus(404, nil), f)
	fail := func(context.Context, Request) (Response, error) { return Response{}, errors.New(secret) }
	rep2 := run1(t, fail, newSt().fixture())
	if !rep.Has(KindFixture) || !rep2.Has(KindError) || strings.Contains(rep.String()+rep2.String(), secret) {
		t.Fatalf("%s %s", rep, rep2)
	}
}

func TestDirtyStartIsReset(t *testing.T) { // U57-01
	s := newSt()
	s.hidden = true
	if rep := run1(t, doStatus(404, nil), s.fixture()); rep.Failed() || rep.Compared != 1 {
		t.Fatalf("a fixture left dirty must be reset before the run: %s", rep)
	}
}
