package objectstore

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func TestProbeErrorNeverPrintsCause(t *testing.T) {
	f, _ := newFake(t, ports.NewCaps(nil, nil))
	f.SetProbeError(errors.New("token=SECRET-xyz"))
	err := f.Probe(context.Background())
	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("probe error leaks cause: %v", err)
	}
}
