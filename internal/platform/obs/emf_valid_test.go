package obs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"
)

var emfUnits = map[string]bool{"Seconds": true, "Microseconds": true, "Milliseconds": true, "Bytes": true, "Kilobytes": true, "Megabytes": true,
	"Gigabytes": true, "Terabytes": true, "Bits": true, "Kilobits": true, "Megabits": true, "Gigabits": true, "Terabits": true, "Percent": true,
	"Count": true, "Bytes/Second": true, "Kilobytes/Second": true, "Megabytes/Second": true, "Gigabytes/Second": true, "Terabytes/Second": true,
	"Bits/Second": true, "Kilobits/Second": true, "Megabits/Second": true, "Gigabits/Second": true, "Terabits/Second": true,
	"Count/Second": true, "None": true}

type emfDirective struct {
	Namespace  *string          `json:"Namespace"`
	Dimensions [][]string       `json:"Dimensions"`
	Metrics    []emfMetricEntry `json:"Metrics"`
}

type emfMetricEntry struct {
	Name              *string  `json:"Name"`
	Unit              *string  `json:"Unit"`
	StorageResolution *float64 `json:"StorageResolution"`
}

// ValidEMF checks one line against the CloudWatch Embedded Metric Format rules. now is the reference time for the Timestamp window
// (integer epoch milliseconds, at most 14 days old and 2 hours ahead).
func ValidEMF(line []byte, now time.Time) error {
	var rec map[string]json.RawMessage
	if err := json.Unmarshal(bytes.TrimSpace(line), &rec); err != nil {
		return err
	}
	var aws struct {
		Timestamp         json.RawMessage   `json:"Timestamp"`
		CloudWatchMetrics []json.RawMessage `json:"CloudWatchMetrics"`
	}
	if err := json.Unmarshal(rec["_aws"], &aws); err != nil {
		return fmt.Errorf("emf: bad _aws: %w", err)
	}
	if err := checkTimestamp(aws.Timestamp, now); err != nil {
		return err
	}
	if len(aws.CloudWatchMetrics) == 0 {
		return errors.New("emf: CloudWatchMetrics empty")
	}
	for _, raw := range aws.CloudWatchMetrics {
		var d emfDirective
		if err := json.Unmarshal(raw, &d); err != nil {
			return fmt.Errorf("emf: bad directive: %w", err)
		}
		if err := checkDirective(d, rec); err != nil {
			return err
		}
	}
	return nil
}

func checkTimestamp(raw json.RawMessage, now time.Time) error {
	n := string(raw)
	ms, err := strconv.ParseInt(n, 10, 64)
	if err != nil || ms < 1e12 {
		return fmt.Errorf("emf: Timestamp %q is not integer epoch milliseconds", n)
	}
	if t := time.UnixMilli(ms); t.Before(now.Add(-14*24*time.Hour)) || t.After(now.Add(2*time.Hour)) {
		return fmt.Errorf("emf: Timestamp %v outside the accepted window", t)
	}
	return nil
}

func checkDirective(d emfDirective, rec map[string]json.RawMessage) error {
	if d.Namespace == nil || *d.Namespace == "" || len(d.Metrics) == 0 || len(d.Metrics) > 100 || len(d.Dimensions) == 0 {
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
		if m.Name == nil || *m.Name == "" {
			return errors.New("emf: metric without Name")
		}
		if m.Unit != nil && !emfUnits[*m.Unit] {
			return fmt.Errorf("emf: unit %q is not a CloudWatch unit", *m.Unit)
		}
		if m.StorageResolution != nil && *m.StorageResolution != 1 && *m.StorageResolution != 60 {
			return errors.New("emf: StorageResolution must be 1 or 60")
		}
		var f float64
		if json.Unmarshal(rec[*m.Name], &f) != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return fmt.Errorf("emf: metric %q has no numeric value", *m.Name)
		}
	}
	return nil
}
