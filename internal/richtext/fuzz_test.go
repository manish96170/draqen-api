package richtext

import (
	"encoding/json"
	"errors"
	"testing"
)

// The seed corpus is committed (testdata/fuzz plus the fixtures); CI runs only the seeds.
func FuzzNormalize(f *testing.F) {
	for _, fx := range loadFixtures(f) {
		f.Add(fx.bytes(), uint8(profileOf(fx.Profile)))
	}
	f.Fuzz(func(t *testing.T, in []byte, p uint8) {
		prof := Profile(p % 4)
		d, err := Normalize(in, Options{Profile: prof})
		if err != nil {
			var ve ValidationError
			if prof >= ProfileIssueField && prof <= ProfileDocument && !errors.As(err, &ve) {
				t.Fatalf("untyped error for a known profile: %v", err)
			}
			return
		}
		again, _ := json.Marshal(d.Canonical)
		d2, err := Normalize(again, Options{Profile: prof})
		if err != nil {
			t.Fatalf("canonical output rejected: %v\n%s", err, again)
		}
		b2, _ := json.Marshal(d2.Canonical)
		if string(again) != string(b2) || d.Text != d2.Text || Etag(d.Canonical) != Etag(d2.Canonical) {
			t.Fatalf("not idempotent:\n%s\n%s", again, b2)
		}
		if len([]rune(d.Preview)) > 500 {
			t.Fatal("preview too long")
		}
	})
}
