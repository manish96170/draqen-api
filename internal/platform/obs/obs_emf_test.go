package obs

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func TestEMFLineValid(t *testing.T) {
	var b bytes.Buffer
	o := newObs(t, &b, WithLevel(Standard))
	o.Metrics.Timing(context.Background(), "http_p95_ms", 20*time.Millisecond, Dim{"route", "/v1/issues/{id}"}, Dim{"method", "GET"})
	o.Metrics.Count(context.Background(), "outbox_unrelayed", 3)
	for _, l := range bytes.Split(bytes.TrimSpace(b.Bytes()), []byte("\n")) {
		if err := ValidEMF(l, t0); err != nil {
			t.Fatalf("%v: %s", err, l)
		}
	}
	if !bytes.Contains(b.Bytes(), []byte(`"Namespace":"Draqen/dev"`)) {
		t.Fatalf("namespace is Draqen/<stage>: %s", b.String())
	}
}

func TestEMFNamespaceIsStageDerived(t *testing.T) {
	for _, st := range Stages {
		var b bytes.Buffer
		newObs(t, &b, WithLevel(Standard), WithStage(st)).Metrics.Count(context.Background(), "dlq_depth", 1)
		if !bytes.Contains(b.Bytes(), []byte(`"Namespace":"Draqen/`+st+`"`)) {
			t.Fatal(b.String())
		}
	}
}
