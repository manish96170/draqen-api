package localkey

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports/conformance"
)

func TestKeyboxConformance(t *testing.T) {
	conformance.RunKeybox(t, func(t conformance.T) conformance.KeyboxSubject {
		f := newFixture(t, "kek-a", "kek-b")
		return conformance.KeyboxSubject{Box: f.box, KEKA: "kek-a", KEKB: "kek-b"}
	})
}
