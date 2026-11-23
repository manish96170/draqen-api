package secretstore

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestProbeErrorNeverPrintsCause(t *testing.T) {
	f := func() *Fake { f, _ := NewFake("env"); return f }()
	f.SetProbeError(errors.New("token=SECRET-xyz"))
	err := f.Probe(context.Background())
	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("probe error leaks cause: %v", err)
	}
}
