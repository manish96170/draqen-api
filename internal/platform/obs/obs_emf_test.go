package obs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"
)

// ValidEMF checks one line against the CloudWatch Embedded Metric Format rules the emitter must keep: an _aws object with a Timestamp
// and CloudWatchMetrics directives (Namespace, Dimensions as arrays of at most 30 string keys, at most 100 Metrics with Name and Unit),
// every metric value present as a finite number, every dimension key present with a string value.
func ValidEMF(line []byte) error {
	var rec map[string]json.RawMessage
	if err := json.Unmarshal(bytes.TrimSpace(line), &rec); err != nil {
		return err
	}
	var aws struct {
		Timestamp         int64
		CloudWatchMetrics []struct {
			Namespace  string
			Dimensions [][]string
			Metrics    []struct{ Name, Unit string }
		}
	}
	if err := json.Unmarshal(rec["_aws"], &aws); err != nil || aws.Timestamp <= 0 || len(aws.CloudWatchMetrics) == 0 {
		return fmt.Errorf("emf: bad _aws: %v", err)
	}
	for _, d := range aws.CloudWatchMetrics {
		if d.Namespace == "" || len(d.Metrics) == 0 || len(d.Metrics) > 100 || len(d.Dimensions) == 0 {
			return errors.New("emf: namespace, metrics (1..100) or dimensions missing")
		}
		for _, set := range d.Dimensions {
			if len(set) > 30 {
				return errors.New("emf: more than 30 dimensions")
			}
			for _, k := range set {
				var s string
				if json.Unmarshal(rec[k], &s) != nil {
					return fmt.Errorf("emf: dimension %q is not a string member", k)
				}
			}
		}
		for _, m := range d.Metrics {
			var f float64
			if m.Name == "" || m.Unit == "" || json.Unmarshal(rec[m.Name], &f) != nil {
				return fmt.Errorf("emf: metric %q has no numeric value or unit", m.Name)
			}
		}
	}
	return nil
}

func TestEMFLineValid(t *testing.T) {
	var b bytes.Buffer
	o := newObs(t, &b, WithLevel(Standard))
	o.Metrics.Timing(context.Background(), "http_p95_ms", 20*time.Millisecond, Dim{"route", "/v1/issues/{id}"}, Dim{"method", "GET"})
	o.Metrics.Count(context.Background(), "outbox_unrelayed", 3)
	for _, l := range bytes.Split(bytes.TrimSpace(b.Bytes()), []byte("\n")) {
		if err := ValidEMF(l); err != nil {
			t.Fatalf("%v: %s", err, l)
		}
	}
	if !bytes.Contains(b.Bytes(), []byte(`"Namespace":"Draqen/dev"`)) {
		t.Fatalf("namespace is Draqen/<stage>: %s", b.String())
	}
}

func TestValidEMFRejects(t *testing.T) {
	for _, bad := range []string{`{}`, `{"_aws":{"Timestamp":1,"CloudWatchMetrics":[{"Namespace":"n","Dimensions":[[]],"Metrics":[{"Name":"m","Unit":"Count"}]}]}}`,
		`{"_aws":{"Timestamp":1,"CloudWatchMetrics":[{"Namespace":"n","Dimensions":[["d"]],"Metrics":[{"Name":"m","Unit":"Count"}]}]},"m":1,"d":3}`} {
		if ValidEMF([]byte(bad)) == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestEMFNamespaceOption(t *testing.T) {
	var b bytes.Buffer
	newObs(t, &b, WithLevel(Standard), WithNamespace("Custom")).Metrics.Count(context.Background(), "dlq_depth", 1)
	if !bytes.Contains(b.Bytes(), []byte(`"Namespace":"Custom"`)) {
		t.Fatal(b.String())
	}
}
